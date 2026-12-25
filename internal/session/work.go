package session

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/brdsmth/beethoven/internal/aidlc"
	"github.com/brdsmth/beethoven/internal/sandbox"
	"github.com/brdsmth/beethoven/internal/store"
)

// SourceWorkflow marks prompts sent by software on its own, such as the
// orchestrator's workflows.
const SourceWorkflow = "workflow"

// What a session waits for when its AI-DLC work has stopped for a person.
const (
	NeedsAnswer   = "needs_answer"
	NeedsApproval = "needs_approval"
)

// workStatus is the status of a session whose last prompt succeeded: work
// that isn't complete never looks finished.
func workStatus(w *aidlc.Work) string {
	switch {
	case w == nil || w.Request == nil:
		return "done"
	case w.Request.Kind == aidlc.Approve:
		return NeedsApproval
	}
	return NeedsAnswer
}

// showsNow reports whether the viewer's latest version of a document, which
// the agent may have shown itself, is what is to be approved.
func (r *runner) showsNow(ctx context.Context, d aidlc.Document) bool {
	files, err := r.m.db.Artifacts(ctx, r.id)
	if err != nil {
		return false
	}
	at, latest := path.Join(Workdir(r.snapshot()), d.Path), store.Artifact{}
	for _, f := range files {
		if f.Path == at && !f.CreatedAt.Before(latest.CreatedAt) {
			latest = f
		}
	}
	if latest.ID == "" {
		return false
	}
	full, err := r.m.db.Artifact(ctx, r.id, latest.ID)
	return err == nil && aidlc.Sum(full.Data) == d.Sum
}

func (r *runner) readWork(ctx context.Context, box string) ([]byte, error) {
	var out bytes.Buffer
	errs := &tail{max: 2 << 10}
	code, err := r.m.box.Exec(ctx, box, sandbox.Cmd{Args: []string{"sh", "-c", aidlc.Script}, Dir: Workdir(r.snapshot()),
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: errs})
	if err == nil && code != 0 {
		err = fmt.Errorf("exit %d: %s", code, strings.TrimSpace(errs.String()))
	}
	return out.Bytes(), err
}

// workBefore is the work found in the repository before a session has done
// any itself. A quick task there mustn't look like it is waiting for the
// answers somebody else's work needs.
func (r *runner) workBefore(ctx context.Context, box string) []byte {
	if r.snapshot().Work != nil {
		return nil
	}
	out, err := r.readWork(ctx, box)
	if err != nil {
		r.m.log.Warn("read work", "session", r.id, "err", err)
	}
	return out
}

// followWork records where the session's work is after a turn, and shows the
// documents a new approval is about. If AI-DLC's files can't be read it says
// so, and the work waits for a person rather than looking finished.
func (r *runner) followWork(box, promptID string, before []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	was := r.snapshot().Work
	out, err := r.readWork(ctx, box)
	if was == nil && (err != nil || bytes.Equal(out, before)) {
		return
	}
	var now *aidlc.Work
	if err == nil {
		now, err = aidlc.Parse(out)
	}
	if err != nil {
		r.emit(promptID, EvWarning, map[string]string{"message": "could not read where the AI-DLC work is: " + err.Error()})
		now = &aidlc.Work{Stages: []aidlc.Stage{}}
		if was != nil {
			*now = *was
		}
		now.Request = &aidlc.Request{Kind: aidlc.Reply, Stage: now.Stage}
	}
	r.update(func(s *store.Session) { s.Work = now })
	if now == nil || now.Request == nil {
		return
	}
	shown := map[aidlc.Document]bool{}
	if was != nil && was.Request != nil {
		for _, d := range was.Request.Documents {
			shown[d] = true
		}
	}
	for _, d := range now.Request.Documents {
		if shown[d] || r.showsNow(ctx, d) {
			continue
		}
		if _, err := r.showFile(ctx, d.Path, ""); err != nil {
			r.m.log.Warn("show document", "session", r.id, "path", d.Path, "err", err)
		}
	}
}
