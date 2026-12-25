package terminal

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mred\x1b[0m\r\nplain\r\n":         "red\nplain\n",
		"10%\r50%\r100%\r\ndone":                  "100%\ndone",
		"long line\rshort\x1b[K\r\n":              "short\n",
		"ab\b\x1b[Kc":                             "ac",
		"\x1b]0;title\x07\x1b]8;;u\x1b\\link é\n": "link é\n",
		"a\x1b[3Cb":                               "a   b",
		"cut \x1b[3":                              "cut",
	} {
		if got := Plain([]byte(in)); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}

func open(t *testing.T) (*Terminal, *os.File, func() string) {
	var mu sync.Mutex
	var end int64
	var got strings.Builder
	term, stdin, err := New("t1", "main", "agent", func(from int64, data []byte) {
		mu.Lock()
		defer mu.Unlock()
		if from < end {
			t.Errorf("output from %d was sent up to %d already", from, end)
		}
		end = from + int64(len(data))
		got.Write(data)
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); term.Close("") })
	return term, stdin, func() string { mu.Lock(); defer mu.Unlock(); return got.String() }
}

func TestRun(t *testing.T) {
	term, stdin, sent := open(t)
	ctx := context.Background()
	term.Write([]byte("\x1b]133;D;0\x07$ \x1b]133;B\x07"))
	if st := term.State(); st.Status != Idle || st.Exit != nil {
		t.Fatalf("at the first prompt: %+v", st)
	}
	go func() {
		b := make([]byte, 1024)
		n, _ := stdin.Read(b)
		if !strings.Contains(string(b[:n]), "{\nmake\nmake test\n}") {
			t.Errorf("typed %q", b[:n])
		}
		// The shell redraws its prompt with the command, then runs it. Its
		// marks may be split across writes.
		term.Write([]byte("$ \x1b]133;B\x07make\r\n\x1b]13"))
		if _, err := term.Run(ctx, "ls", 0); !errors.Is(err, ErrBusy) {
			t.Errorf("a second command: %v", err)
		}
		term.Write([]byte("3;C\x07FAIL\r\n\x1b]133;"))
		term.Write([]byte("D;2\x07$ \x1b]133;B\x07"))
	}()
	res, err := term.Run(ctx, "make\r\nmake test\n", 5*time.Second)
	if err != nil || res.Output != "FAIL\n" || res.Exit != 2 || res.Running {
		t.Errorf("result = %+v, %v", res, err)
	}
	if st := term.State(); st.Status != Idle || *st.Exit != 2 {
		t.Errorf("after: %+v", st)
	}
	time.Sleep(3 * flushEvery)
	if !strings.HasSuffix(sent(), "$ \x1b]133;B\x07") {
		t.Errorf("sent %q", sent())
	}
	if _, err := term.Run(ctx, "echo \x1b[201~", 0); err == nil {
		t.Error("ran a command with control characters")
	}
	term.Write([]byte("\x1b]133;D;nonsense\x07")) // printed by a program
	term.Close("")
	if _, err := term.Run(ctx, "ls", 0); !errors.Is(err, ErrClosed) {
		t.Errorf("on a closed terminal: %v", err)
	}
}

func TestFlood(t *testing.T) {
	term, _, sent := open(t)
	line := []byte(strings.Repeat("x", 99) + "\n")
	for range 10000 {
		term.Write(line)
	}
	term.Write([]byte("the end\n"))
	time.Sleep(3 * flushEvery)
	from, data := term.Snapshot()
	if len(data) > 2*keep || from == 0 || !strings.HasSuffix(string(data), "the end\n") {
		t.Errorf("kept %d bytes from %d", len(data), from)
	}
	if got := sent(); !strings.HasSuffix(got, "the end\n") {
		t.Error("the last output wasn't sent")
	}
}
