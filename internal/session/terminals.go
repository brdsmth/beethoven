package session

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/brdsmth/beethoven/internal/sandbox"
	"github.com/brdsmth/beethoven/internal/store"
	"github.com/brdsmth/beethoven/internal/terminal"
)

// A session's terminals are shells in its sandbox that people and the agent
// share: each sees what the other runs. They live as long as the sandbox
// runs and don't keep it running; typing in one puts off its idle stop.

// maxTerminals bounds a session's terminals, closed ones included.
const maxTerminals = 8

// term is a terminal and how to end its shell.
type term struct {
	*terminal.Terminal
	kill context.CancelFunc
}

// TerminalOutput is an EvTerminalOutput event: output from an offset in all
// the terminal has printed, so that a client can tell what it already has.
type TerminalOutput struct {
	ID   string `json:"id"`
	From int64  `json:"from"`
	Data []byte `json:"data"` // base64 in JSON
}

var terminalName = regexp.MustCompile(`^[\w][\w .:-]{0,39}$`)

// OpenTerminal opens a new terminal for a person, starting the sandbox if
// needed.
func (m *Manager) OpenTerminal(ctx context.Context, sessionID string, author store.Author) (terminal.State, error) {
	r, err := m.runner(ctx, sessionID)
	if err != nil {
		return terminal.State{}, err
	}
	t, err := r.openTerminal(ctx, "", "person", author)
	if err != nil {
		return terminal.State{}, err
	}
	return t.State(), nil
}

// RunInTerminal runs a command for the agent in the terminal called name,
// opening it if needed, and waits up to d for it to finish.
func (m *Manager) RunInTerminal(ctx context.Context, sessionID, name, command string, d time.Duration) (terminal.Result, error) {
	r, err := m.runner(ctx, sessionID)
	if err != nil {
		return terminal.Result{}, err
	}
	t, err := r.openTerminal(ctx, firstOf(strings.TrimSpace(name), "main"), "agent", store.Author{})
	if err != nil {
		return terminal.Result{}, err
	}
	return t.Run(ctx, command, d)
}

// TerminalNamed finds a terminal by the name the agent knows it by; ""
// finds "main".
func (m *Manager) TerminalNamed(ctx context.Context, sessionID, name string) (*terminal.Terminal, error) {
	r, err := m.runner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	name = firstOf(strings.TrimSpace(name), "main")
	var names []string
	for _, t := range r.terminals() {
		st := t.State()
		if st.Name == name {
			return t.Terminal, nil
		}
		names = append(names, st.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%w: no terminal is open", ErrInvalid)
	}
	return nil, fmt.Errorf("%w: no terminal called %q; there is %s", ErrInvalid, name, strings.Join(names, ", "))
}

// Terminals lists a session's terminals, oldest first.
func (m *Manager) Terminals(ctx context.Context, sessionID string) ([]*terminal.Terminal, error) {
	r, err := m.runner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var out []*terminal.Terminal
	for _, t := range r.terminals() {
		out = append(out, t.Terminal)
	}
	return out, nil
}

// TypeInTerminal sends a person's keystrokes to a terminal.
func (m *Manager) TypeInTerminal(ctx context.Context, sessionID, id, data string) error {
	r, t, err := m.terminal(ctx, sessionID, id)
	if err != nil {
		return err
	}
	if err := t.Input(data); err != nil {
		return err
	}
	r.touch()
	return nil
}

// ResizeTerminal fits a terminal to a person's view of it.
func (m *Manager) ResizeTerminal(ctx context.Context, sessionID, id string, cols, rows int) error {
	r, t, err := m.terminal(ctx, sessionID, id)
	if err != nil {
		return err
	}
	cols, rows = min(max(cols, 20), 400), min(max(rows, 5), 200)
	r.resizeMu.Lock()
	defer r.resizeMu.Unlock()
	st := t.State()
	if st.Status == terminal.Closed || (st.Cols == cols && st.Rows == rows) {
		return nil
	}
	if st.Status == terminal.Starting {
		return fmt.Errorf("%w: the terminal is starting", store.ErrConflict)
	}
	out := &tail{max: 1 << 10}
	code, err := m.box.Exec(ctx, r.snapshot().SandboxID, sandbox.Cmd{Args: terminal.Resize(id, cols, rows), Stdout: out, Stderr: out})
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("resizing the terminal failed: %s", strings.TrimSpace(out.String()))
	}
	t.Resized(cols, rows)
	return nil
}

// CloseTerminal ends a terminal and whatever runs in it, and forgets it.
func (m *Manager) CloseTerminal(ctx context.Context, sessionID, id string) error {
	r, t, err := m.terminal(ctx, sessionID, id)
	if err != nil {
		return err
	}
	t.kill()
	r.termMu.Lock()
	r.terms = slices.DeleteFunc(r.terms, func(x *term) bool { return x == t })
	r.termMu.Unlock()
	r.publishTerminals()
	return nil
}

func (m *Manager) terminal(ctx context.Context, sessionID, id string) (*runner, *term, error) {
	r, err := m.runner(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range r.terminals() {
		if t.State().ID == id {
			return r, t, nil
		}
	}
	return nil, nil, ErrNotFound
}

// ------------------------------------------------------------------ runner

func (r *runner) terminals() []*term {
	r.termMu.Lock()
	defer r.termMu.Unlock()
	return slices.Clone(r.terms)
}

// publishTerminals announces the state of all the session's terminals.
func (r *runner) publishTerminals() {
	r.termMu.Lock()
	defer r.termMu.Unlock()
	states := []terminal.State{}
	for _, t := range r.terms {
		states = append(states, t.State())
	}
	r.publish("", EvTerminals, states)
}

// openTerminal returns the open terminal called name, or opens it. Without
// a name it opens a new one.
func (r *runner) openTerminal(ctx context.Context, name, by string, author store.Author) (*term, error) {
	if name != "" && !terminalName.MatchString(name) {
		return nil, fmt.Errorf("%w: a terminal's name is up to 40 letters, digits, spaces and . : _ -", ErrInvalid)
	}
	s := r.snapshot()
	if s.Archived {
		return nil, fmt.Errorf("%w: the session is archived", ErrInvalid)
	}
	// Not cancelled with the request: a half-done boot fails the sandbox.
	ctx = context.WithoutCancel(ctx)
	box, release, err := r.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	eff, err := r.m.Effective(ctx, s.EnvironmentID)
	if err != nil {
		return nil, err
	}
	// The agent's environment, committing as whoever opened the terminal, or
	// as the author of the prompt the agent is working on.
	p := store.Prompt{Author: author}
	if author == (store.Author{}) {
		p.Author = r.promptAuthor()
	}
	env, err := r.m.turnEnv(ctx, s, p, eff)
	if err != nil {
		return nil, err
	}
	env["TERM"], env["COLORTERM"] = "xterm-256color", "truecolor"
	if env["LANG"] == "" {
		env["LANG"] = "C.UTF-8"
	}

	t, created, err := r.addTerminal(name, by, box, env)
	if created {
		r.publishTerminals()
	}
	return t, err
}

func (r *runner) addTerminal(name, by, box string, env map[string]string) (*term, bool, error) {
	r.termMu.Lock()
	defer r.termMu.Unlock()
	taken := map[string]bool{}
	for _, t := range r.terms {
		st := t.State()
		if st.Name == name && st.Status != terminal.Closed {
			return t, false, nil
		}
		taken[st.Name] = true
	}
	for i := 1; name == ""; i++ {
		if n := fmt.Sprintf("shell %d", i); !taken[n] {
			name = n
		}
	}
	// A new terminal replaces a closed one of its name, and at the limit,
	// the oldest closed one.
	r.terms = slices.DeleteFunc(r.terms, func(t *term) bool {
		st := t.State()
		return st.Name == name && st.Status == terminal.Closed
	})
	if len(r.terms) >= maxTerminals {
		i := slices.IndexFunc(r.terms, func(t *term) bool { return t.State().Status == terminal.Closed })
		if i < 0 {
			return nil, false, fmt.Errorf("%w: %d terminals are open; close one or use one of them", ErrInvalid, maxTerminals)
		}
		r.terms = slices.Delete(r.terms, i, i+1)
	}
	if r.m.ctx.Err() != nil {
		return nil, false, errors.New("the server is shutting down")
	}
	id := store.NewID()
	t, stdin, err := terminal.New(id, name, by, func(from int64, data []byte) {
		r.publish("", EvTerminalOutput, TerminalOutput{ID: id, From: from, Data: data})
	}, r.publishTerminals)
	if err != nil {
		return nil, false, err
	}
	ctx, kill := context.WithCancel(r.m.ctx)
	x := &term{Terminal: t, kill: kill}
	r.terms = append(r.terms, x)
	r.m.turns.Add(1)
	go func() {
		defer r.m.turns.Done()
		defer kill()
		code, err := r.m.box.Exec(ctx, box, sandbox.Cmd{Args: terminal.Shell(id), Env: env, Dir: Workdir(r.snapshot()),
			Stdin: stdin, Stdout: t, Stderr: t})
		stdin.Close()
		switch {
		case ctx.Err() != nil:
			t.Close("closed")
		case err != nil:
			t.Close("closed: " + err.Error())
		case r.snapshot().Sandbox != "ready" || code == 137:
			t.Close("closed: the sandbox stopped")
		default:
			t.Close("exited")
		}
	}()
	return x, true, nil
}

func (r *runner) promptAuthor() store.Author {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.turn != nil {
		return r.turn.prompt.Author
	}
	return r.s.Author
}

// touch puts off the sandbox's idle stop: someone is typing.
func (r *runner) touch() {
	r.termMu.Lock()
	recent := time.Since(r.touched) < 20*time.Second
	if !recent {
		r.touched = time.Now()
	}
	r.termMu.Unlock()
	if recent {
		return
	}
	go func() { // the lock may be held for as long as a boot
		r.sbMu.Lock()
		defer r.sbMu.Unlock()
		r.armIdle()
	}()
}
