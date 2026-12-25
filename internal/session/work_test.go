package session_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/brdsmth/beethoven/internal/aidlc"
	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
)

func recorded(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../aidlc/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitSession(t *testing.T, env *fake.Env, id, status string) store.Session {
	t.Helper()
	var s store.Session
	fake.WaitFor(t, "session "+status, func() bool { s, _ = env.DB.Session(ctx, id); return s.Status == status })
	return s
}

// follow sends a follow-up during which the agent leaves work as given.
func follow(t *testing.T, env *fake.Env, id string, work []byte) {
	t.Helper()
	env.Box.LeaveWork(work)
	p, err := env.M.Enqueue(ctx, id, session.PromptInput{Content: "go on", Author: jane, Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, env, p.ID, store.Done)
}

func TestWorkWaitsForPeople(t *testing.T) {
	env := fake.NewEnv(t)
	s, p := submit(t, env, "hello")
	waitStatus(t, env, p.ID, store.Done)
	if s = waitSession(t, env, s.ID, "done"); s.Work != nil {
		t.Fatalf("a quick task has work: %+v", s.Work)
	}
	follow(t, env, s.ID, recorded(t, "questions.txt"))
	waitSession(t, env, s.ID, session.NeedsAnswer)
	follow(t, env, s.ID, recorded(t, "approval.txt"))
	s = waitSession(t, env, s.ID, session.NeedsApproval)
	if len(s.Work.Request.Documents) != 3 {
		t.Fatalf("request = %+v", s.Work.Request)
	}
	follow(t, env, s.ID, []byte("garbage\n"))
	if s = waitSession(t, env, s.ID, session.NeedsAnswer); s.Work.Stage != "code-generation" || s.Work.Request.Kind != aidlc.Reply {
		t.Fatalf("unreadable work = %+v", s.Work)
	}
	follow(t, env, s.ID, bytes.ReplaceAll(recorded(t, "approval.txt"), []byte(`"in-flight"`), []byte(`"complete" `)))
	waitSession(t, env, s.ID, "done")
}

// A document is shown when an approval is about it, again only if it changed.
func TestDocumentsToApproveAreShownOnce(t *testing.T) {
	env := fake.NewEnv(t)
	s, p := submit(t, env, "hello")
	waitStatus(t, env, p.ID, store.Done)
	out := recorded(t, "approval.txt")
	w, err := aidlc.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range w.Request.Documents { // as recorded, each framed by its size and path
		_, rest, _ := bytes.Cut(out, []byte(" "+d.Path+"\n"))
		body, _, _ := bytes.Cut(rest, []byte("::file "))
		env.Box.PutFile("/workspace/"+d.Path, body)
	}
	count := func() int { fs, _ := env.DB.Artifacts(ctx, s.ID); return len(fs) }
	first := w.Request.Documents[0].Path
	if _, err := env.M.ShowFile(ctx, s.ID, first, ""); err != nil { // the agent showed this one itself
		t.Fatal(err)
	}
	follow(t, env, s.ID, out)
	waitSession(t, env, s.ID, session.NeedsApproval)
	if n := count(); n != 3 {
		t.Fatalf("%d files shown, want 3", n)
	}
	follow(t, env, s.ID, out)
	if n := count(); n != 3 {
		t.Fatalf("%d files shown after a turn that changed nothing, want 3", n)
	}
}

func TestQuickTaskIgnoresWorkAlreadyInTheRepository(t *testing.T) {
	env := fake.NewEnv(t)
	env.Box.PutWork(recorded(t, "approval.txt"))
	s, p := submit(t, env, "fix a typo")
	waitStatus(t, env, p.ID, store.Done)
	if s = waitSession(t, env, s.ID, "done"); s.Work != nil {
		t.Fatalf("work = %+v", s.Work)
	}
}
