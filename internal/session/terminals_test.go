package session_test

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
	"github.com/brdsmth/beethoven/internal/terminal"
)

func TestTerminals(t *testing.T) {
	env := fake.NewEnv(t)
	s, p := submit(t, env, "hello", func(*session.Request) {})
	waitStatus(t, env, p.ID, store.Done)
	sub := env.M.Hub().Subscribe(s.ID)
	defer env.M.Hub().Unsubscribe(sub)

	// The agent's terminal: opened once, used by name.
	for _, want := range []string{"one", "two"} {
		res, err := env.M.RunInTerminal(ctx, s.ID, "", "echo "+want, 5*time.Second)
		if err != nil || strings.TrimSpace(res.Output) != want || res.Exit != 0 {
			t.Fatalf("echo %s = %+v, %v", want, res, err)
		}
	}
	list, _ := env.M.Terminals(ctx, s.ID)
	if len(list) != 1 || list[0].State().Name != "main" || list[0].State().By != "agent" {
		t.Fatalf("terminals = %+v", list)
	}
	id := list[0].State().ID

	// People watch it live.
	var seen strings.Builder
	timeout := time.After(5 * time.Second)
	for !strings.Contains(seen.String(), "two\r\n") {
		select {
		case e := <-sub.C:
			var out session.TerminalOutput
			if e.Type == session.EvTerminalOutput && json.Unmarshal(e.Data, &out) == nil && out.ID == id {
				seen.Write(out.Data)
			}
			if e.Seq != 0 {
				t.Errorf("%s was stored", e.Type)
			}
		case <-timeout:
			t.Fatalf("saw only %q", seen.String())
		}
	}

	// A server keeps running past the wait, and a person can stop it.
	res, err := env.M.RunInTerminal(ctx, s.ID, "server", "serve", 100*time.Millisecond)
	if err != nil || !res.Running || strings.TrimSpace(res.Output) != "listening" {
		t.Fatalf("serve = %+v, %v", res, err)
	}
	if _, err := env.M.RunInTerminal(ctx, s.ID, "server", "echo x", 0); !errors.Is(err, terminal.ErrBusy) {
		t.Errorf("a second command in a busy terminal: %v", err)
	}
	server, err := env.M.TerminalNamed(ctx, s.ID, "server")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.M.TypeInTerminal(ctx, s.ID, server.State().ID, "\x03"); err != nil {
		t.Fatal(err)
	}
	fake.WaitFor(t, "the server to stop", func() bool { return server.State().Status == terminal.Idle })

	// A person's own, resized to their view and closed.
	mine, err := env.M.OpenTerminal(ctx, s.ID, store.Author{Name: "Jane", Email: "jane@example.com"})
	if err != nil || mine.Name != "shell 1" || mine.By != "person" {
		t.Fatalf("opened %+v, %v", mine, err)
	}
	fake.WaitFor(t, "a prompt", func() bool {
		x, _ := env.M.TerminalNamed(ctx, s.ID, "shell 1")
		return x.State().Status == terminal.Idle
	})
	if err := env.M.ResizeTerminal(ctx, s.ID, mine.ID, 1, 50); err != nil {
		t.Fatal(err)
	}
	if x, _ := env.M.TerminalNamed(ctx, s.ID, "shell 1"); x.State().Cols != 20 || x.State().Rows != 50 {
		t.Errorf("size = %+v", x.State())
	}
	if err := env.M.CloseTerminal(ctx, s.ID, mine.ID); err != nil {
		t.Fatal(err)
	}
	if err := env.M.TypeInTerminal(ctx, s.ID, mine.ID, "x"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("typing in a closed terminal: %v", err)
	}

	// One that exited is replaced by the next of its name.
	if _, err := env.M.RunInTerminal(ctx, s.ID, "main", "exit", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	fake.WaitFor(t, "exit", func() bool { return list[0].State().Status == terminal.Closed })
	if _, err := env.M.RunInTerminal(ctx, s.ID, "main", "echo back", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if x, _ := env.M.TerminalNamed(ctx, s.ID, "main"); x.State().ID == id {
		t.Error("the closed terminal was reused")
	}

	env.M.Archive(ctx, s.ID, true)
	if _, err := env.M.OpenTerminal(ctx, s.ID, store.Author{}); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("opening one in an archived session: %v", err)
	}
}

// TestDockerTerminal runs a real shell on a pseudo-terminal in a container.
func TestDockerTerminal(t *testing.T) {
	env, _ := dockerEnv(t)
	s, p := submit(t, env, "hello", func(*session.Request) {})
	cleanupContainer(t, s.ID)
	slowWait(t, env, p.ID, store.Done)
	env.DB.SetSecret(ctx, "", "API_KEY", "k-1")

	runIn := func(name, command string, wait time.Duration) terminal.Result {
		t.Helper()
		res, err := env.M.RunInTerminal(ctx, s.ID, name, command, wait)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return res
	}
	if res := runIn("", "test -t 0 && test -t 1 && echo \"$API_KEY $(pwd)!\"\nfalse", 10*time.Second); res.Output != "k-1 "+session.Workdir(s)+"!\n" || res.Exit != 1 {
		t.Errorf("result = %+v", res)
	}
	// Longer than the terminal is wide, so the shell redraws while it's typed.
	long := strings.Repeat("abcdefghij", 40)
	if res := runIn("", "echo "+long+" | wc -c", 10*time.Second); strings.TrimSpace(res.Output) != "401" {
		t.Errorf("a long command = %+v", res)
	}
	if res := runIn("", "if )", 10*time.Second); res.Exit != 2 || !strings.Contains(res.Output, "syntax error") {
		t.Errorf("a syntax error = %+v", res)
	}
	if res := runIn("", "cd /tmp; X=1", 10*time.Second); res.Exit != 0 || res.Output != "" {
		t.Errorf("cd = %+v", res)
	}
	x, _ := env.M.TerminalNamed(ctx, s.ID, "")
	if err := env.M.ResizeTerminal(ctx, s.ID, x.State().ID, 77, 21); err != nil {
		t.Fatal(err)
	}
	if res := runIn("", "echo $X $(pwd) $(stty size)", 10*time.Second); res.Output != "1 /tmp 21 77\n" {
		t.Errorf("after resizing = %+v", res)
	}

	// Closing one ends what runs in it.
	ps := func() string {
		out, _ := exec.Command("docker", "exec", "beethoven-"+s.ID, "ps", "-o", "args").Output()
		return string(out)
	}
	if res := runIn("server", "sleep 321", time.Second); !res.Running {
		t.Errorf("sleep = %+v", res)
	}
	server, _ := env.M.TerminalNamed(ctx, s.ID, "server")
	if !strings.Contains(ps(), "sleep 321") {
		t.Error("sleep isn't running")
	}
	env.M.CloseTerminal(ctx, s.ID, server.State().ID)
	fake.WaitFor(t, "sleep to end", func() bool { return !strings.Contains(ps(), "sleep 321") })

	// The idle stop closes the rest.
	deadline := time.Now().Add(30 * time.Second)
	for x.State().Status != terminal.Closed {
		if time.Now().After(deadline) {
			t.Fatal("the terminal outlived its sandbox")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if text, _ := x.Read(ctx, 0); !strings.Contains(text, "the sandbox stopped") {
		t.Errorf("it ends with %q", text)
	}
}
