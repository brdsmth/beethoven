package aidlc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkWaitsForItsPlan(t *testing.T) {
	dir := t.TempDir()
	put := func(name, data string, age time.Duration) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	read := func() *Work {
		t.Helper()
		cmd := exec.Command("sh", "-c", Script)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		w, err := Parse(out)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	const sessions, intents = "aidlc/.aidlc-engine/sessions/", "aidlc/spaces/default/intents/"
	put("aidlc/notes", "", 0)
	if w := read(); w != nil {
		t.Fatalf("set up, nothing asked: %+v", w)
	}
	put(sessions+"questions/4aef.json", `{"id":"4aef","text":"Convert CSV"}`, time.Hour)
	put(sessions+"s1.plan-question", "4aef\n", time.Hour)
	waits := func(when string) {
		t.Helper()
		if w := read(); w == nil || w.Title != "Convert CSV" || w.Complete || w.Request == nil || w.Request.Kind != Reply {
			t.Fatalf("%s: %+v", when, w)
		}
	}
	waits("first work")
	put(intents+"old/aidlc-state.md", "- **Scope**: express\n### INITIALIZATION PHASE\n- [x] workspace-scaffold — EXECUTE\n", 2*time.Hour)
	put(intents+"intents.json", `[{"dirName":"old","slug":"old","status":"complete"}]`, 2*time.Hour)
	waits("after earlier work")
	put(intents+"intents.json", `[{"dirName":"old","slug":"old","status":"complete"}]`, 0) // agreed: the list moved on
	if w := read(); w == nil || w.ID != "old" {
		t.Fatalf("answered: %+v", w)
	}
}
