// Package terminal is the server's side of a shell running on a
// pseudo-terminal in a sandbox: what it has printed, whether it is at its
// prompt, and how to type into it. The shell marks its prompt and each
// command's end in its output (see Shell), so that a command run for an
// agent has an output and an exit code while people watch the same screen.
package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	keep       = 256 << 10 // output kept for replay and reading
	burst      = 32 << 10  // the most one flush sends; what a flood printed before it is skipped
	flushEvery = 50 * time.Millisecond

	Cols, Rows = 100, 30 // until someone looks at it
)

// Statuses.
const (
	Starting = "starting"
	Idle     = "idle" // at the shell's prompt
	Busy     = "busy" // running a command
	Closed   = "closed"
)

var (
	ErrBusy   = errors.New("the terminal is busy")
	ErrClosed = errors.New("the terminal is closed")
)

type State struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	By       string    `json:"by"` // who opened it: agent or person
	Status   string    `json:"status"`
	Command  string    `json:"command,omitempty"` // the last one the agent ran
	Exit     *int      `json:"exit,omitempty"`    // of the last command that finished
	Cols     int       `json:"cols"`
	Rows     int       `json:"rows"`
	OpenedAt time.Time `json:"opened_at"`
}

// Terminal implements io.Writer for the shell's output.
type Terminal struct {
	in      *os.File
	output  func(from int64, data []byte) // called in order; must not block or call back
	changed func()                        // the state changed; called without locks held

	mu      sync.Mutex
	st      State
	buf     []byte // the last output; buf[0] is at offset start
	start   int64
	sent    int64 // output up to here was passed on
	timer   bool  // a flush is scheduled
	mark    []byte
	sentCmd bool // a command was typed for Run and hasn't finished
	done    int  // commands finished
	outFrom int64
	outTo   int64
	news    chan struct{} // closed and replaced whenever anything changes
}

// New makes a terminal whose shell reads from the returned file.
func New(id, name, by string, output func(from int64, data []byte), changed func()) (*Terminal, *os.File, error) {
	r, w, err := os.Pipe() // a real file: a process that takes it as stdin needs no copying goroutine
	if err != nil {
		return nil, nil, err
	}
	return &Terminal{in: w, output: output, changed: changed, news: make(chan struct{}),
		st: State{ID: id, Name: name, By: by, Status: Starting, Cols: Cols, Rows: Rows, OpenedAt: time.Now()}}, r, nil
}

func (t *Terminal) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st
}

// Snapshot returns the kept output and the offset it starts at.
func (t *Terminal) Snapshot() (from int64, data []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.start, bytes.Clone(t.buf)
}

// ------------------------------------------------------------------ output

func (t *Terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	before := t.st
	at := t.end()
	t.buf = append(t.buf, p...)
	for i, b := range p {
		t.scan(b, at+int64(i)+1)
	}
	if len(t.buf) > 2*keep {
		cut := lineStart(t.buf, len(t.buf)-keep)
		t.buf = bytes.Clone(t.buf[cut:])
		t.start += int64(cut)
	}
	if !t.timer {
		t.timer = true
		time.AfterFunc(flushEvery, t.flush)
	}
	t.wake()
	changed := before != t.st
	t.mu.Unlock()
	if changed {
		t.changed()
	}
	return len(p), nil
}

func (t *Terminal) end() int64 { return t.start + int64(len(t.buf)) }

func (t *Terminal) flush() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.timer = false
	from := max(t.sent, t.start)
	if t.end()-from > burst {
		from = t.start + int64(lineStart(t.buf, len(t.buf)-burst))
	}
	t.sent = t.end()
	if from < t.sent {
		t.output(from, bytes.Clone(t.buf[from-t.start:]))
	}
}

// lineStart is the start of the first line at or after i, or i itself when
// none is near.
func lineStart(b []byte, i int) int {
	if n := bytes.IndexByte(b[i:min(len(b), i+4096)], '\n'); n >= 0 {
		return i + n + 1
	}
	return i
}

const markStart = "\x1b]133;"

// scan looks for the shell's marks; after is the offset following b. mu held.
//
//	C        a command starts
//	D;<exit> it finished; also printed before the first prompt
//	B        the prompt is up and the shell reads input
func (t *Terminal) scan(b byte, after int64) {
	if b == 0x1b {
		t.mark = append(t.mark[:0], b)
		return
	}
	if len(t.mark) == 0 {
		return
	}
	n := len(t.mark)
	if n >= 32 || (n < len(markStart) && b != markStart[n]) {
		t.mark = t.mark[:0]
		return
	}
	if b != 7 {
		t.mark = append(t.mark, b)
		return
	}
	m := string(t.mark[len(markStart):])
	from := after - int64(n) - 1
	t.mark = t.mark[:0]
	switch {
	case m == "C":
		t.st.Status = Busy
		t.outFrom = after
	case strings.HasPrefix(m, "D;"):
		code, err := strconv.Atoi(m[2:])
		if err != nil {
			return
		}
		if t.st.Status != Starting {
			t.st.Exit = &code
			t.done++
		}
		t.sentCmd = false
		t.outTo = from
	case m == "B" && !t.sentCmd: // the shell also redraws its prompt while a command is typed
		t.st.Status = Idle
	}
}

// wake tells everyone waiting to look again. mu held.
func (t *Terminal) wake() {
	close(t.news)
	t.news = make(chan struct{})
}

// wait blocks until cond (called with mu held) holds, ctx ends or d passes.
func (t *Terminal) wait(ctx context.Context, d time.Duration, cond func() bool) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		t.mu.Lock()
		ok, news := cond(), t.news
		t.mu.Unlock()
		if ok {
			return true
		}
		select {
		case <-news:
		case <-timer.C:
			return false
		case <-ctx.Done():
			return false
		}
	}
}

// ------------------------------------------------------------------- input

// Input types data into the terminal.
func (t *Terminal) Input(data string) error {
	if t.State().Status == Closed {
		return ErrClosed
	}
	// A program that never reads its input fills the pipe; don't wait forever.
	t.in.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(t.in, data); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return fmt.Errorf("%w: it isn't reading its input", ErrBusy)
		}
		return ErrClosed
	}
	return nil
}

// Resized records the size the pseudo-terminal now has.
func (t *Terminal) Resized(cols, rows int) {
	t.mu.Lock()
	t.st.Cols, t.st.Rows = cols, rows
	t.mu.Unlock()
	t.changed()
}

// Close ends the terminal once its shell has, printing why if note is set.
func (t *Terminal) Close(note string) {
	if note != "" {
		t.Write([]byte("\r\n\x1b[2m[" + note + "]\x1b[0m\r\n"))
	}
	t.mu.Lock()
	t.st.Status = Closed
	t.wake()
	t.mu.Unlock()
	t.in.Close()
	t.changed()
}

// Result is what a command printed, as plain text.
type Result struct {
	Output  string
	Running bool // it hadn't finished when the wait ended
	Exit    int
}

// Run types a command at the prompt and waits up to d for it to finish.
// It keeps running after that, in view.
func (t *Terminal) Run(ctx context.Context, command string, d time.Duration) (Result, error) {
	command = strings.TrimSpace(strings.ReplaceAll(command, "\r\n", "\n"))
	if command == "" {
		return Result{}, errors.New("say which command to run")
	}
	if i := strings.IndexFunc(command, func(r rune) bool { return (r < ' ' && r != '\n' && r != '\t') || r == 0x7f }); i >= 0 {
		return Result{}, errors.New("the command contains control characters")
	}
	if !t.wait(ctx, 15*time.Second, func() bool { return t.st.Status != Starting }) {
		return Result{}, errors.New("the terminal's shell didn't start")
	}
	t.mu.Lock()
	if t.st.Status != Idle {
		defer t.mu.Unlock()
		if t.st.Status == Closed {
			return Result{}, fmt.Errorf("%w: %s", ErrClosed, strings.TrimSpace(clipStart(Plain(t.buf), 1000)))
		}
		return Result{}, fmt.Errorf("%w running %q", ErrBusy, t.st.Command)
	}
	t.st.Status, t.st.Command, t.sentCmd = Busy, command, true
	n, typed := t.done, t.end()
	t.outFrom = typed
	t.mu.Unlock()
	t.changed()

	line := command
	if strings.Contains(line, "\n") {
		line = "{\n" + line + "\n}" // one command, so it finishes once
	}
	// Clear anything half-typed, then paste, which readline takes literally.
	if err := t.Input("\x05\x15\x1b[200~" + line + "\x1b[201~\r"); err != nil {
		return Result{}, err
	}
	t.wait(ctx, d, func() bool { return t.done > n || t.st.Status == Closed })

	t.mu.Lock()
	defer t.mu.Unlock()
	from, to := max(t.outFrom, t.start), t.end()
	r := Result{Running: t.done == n && t.st.Status != Closed}
	if t.done > n {
		to = max(from, t.outTo)
		r.Exit = *t.st.Exit
	} else if t.st.Status == Closed {
		r.Exit = -1
	}
	r.Output = Plain(t.buf[from-t.start : to-t.start])
	return r, nil
}

// Read returns the end of what the terminal shows, as plain text, first
// waiting up to d for a running command to finish.
func (t *Terminal) Read(ctx context.Context, d time.Duration) (string, State) {
	if d > 0 {
		t.wait(ctx, d, func() bool { return t.st.Status != Busy })
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return Plain(t.buf), t.st
}

func clipStart(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-n:], "")
}
