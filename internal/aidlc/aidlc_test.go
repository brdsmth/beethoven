package aidlc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parse(t *testing.T, out []byte) *Work {
	t.Helper()
	w, err := Parse(out)
	if err != nil || w == nil {
		t.Fatalf("Parse: %v, %v", w, err)
	}
	return w
}

// swap edits a recording, keeping its byte counts right.
func swap(t *testing.T, out []byte, old, new string) []byte {
	t.Helper()
	files, err := split(out)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	found := false
	for _, f := range files {
		found = found || strings.Contains(f.data, old)
		b.WriteString(frame(f.path, strings.ReplaceAll(f.data, old, new)))
	}
	if !found {
		t.Fatalf("%q isn't in the recording", old)
	}
	return []byte(b.String())
}

func TestAWaitingGateIsAnApproval(t *testing.T) {
	w := parse(t, load(t, "approval.txt"))
	if w.Workflow != "express" || w.Stage != "code-generation" || w.Phase != "construction" || w.Complete {
		t.Fatalf("work = %+v", w)
	}
	if len(w.Stages) != 9 { // the skipped ones are left out
		t.Fatalf("stages = %+v", w.Stages)
	}
	r := w.Request
	if r.Kind != Approve || r.Stage != "code-generation" || len(r.Questions) != 0 || len(r.Documents) != 3 {
		t.Fatalf("request = %+v", r)
	}
}

func TestUnansweredQuestionsAreAsked(t *testing.T) {
	out := load(t, "questions.txt")
	r := parse(t, out).Request
	if r.Kind != Questions || len(r.Questions) != 3 {
		t.Fatalf("request = %+v", r)
	}
	q := r.Questions[0]
	if q.ID != "Q1" || q.Role != "Product owner" || len(q.Options) != 4 || q.Options[0] != "Add, list, mark done, and delete" || q.Text == "" {
		t.Fatalf("question = %+v", q)
	}
	r = parse(t, swap(t, out, "[Answer]: ", "[Answer]: A")).Request
	if r.Kind != Reply || len(r.Questions) != 0 {
		t.Fatalf("answered, request = %+v", r)
	}
}

func TestFinishedWorkAsksNothing(t *testing.T) {
	w := parse(t, swap(t, load(t, "approval.txt"), `"in-flight"`, `"complete"`))
	if !w.Complete || w.Request != nil {
		t.Fatalf("work = %+v", w)
	}
}

func TestUnreadableStateIsAnError(t *testing.T) {
	out := load(t, "approval.txt")
	for name, bad := range map[string][]byte{
		"unknown box": swap(t, out, "- [?] code-generation", "- [~] code-generation"),
		"no stages":   swap(t, out, "- [", "* ["),
		"truncated":   out[:len(out)/2],
		"noise":       []byte("sh: not found\n"),
	} {
		if w, err := Parse(bad); err == nil {
			t.Errorf("%s: got %+v", name, w)
		}
	}
	if w, err := Parse(nil); w != nil || err != nil {
		t.Errorf("nothing: %v, %v", w, err)
	}
}

func TestScriptPrintsWhatParseReads(t *testing.T) {
	dir := t.TempDir()
	run := func() []byte {
		c := exec.Command("sh", "-c", Script)
		c.Dir = dir
		out, err := c.Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run(); len(out) != 0 {
		t.Fatalf("without work: %q", out)
	}
	files, _ := split(load(t, "approval.txt"))
	for _, f := range files {
		p := filepath.Join(dir, f.path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(f.data), 0o644)
	}
	if w := parse(t, run()); w.Request.Kind != Approve || len(w.Request.Documents) != 3 {
		t.Fatalf("work = %+v", w)
	}
}

func frame(path, data string) string {
	return "::file " + strconv.Itoa(len(data)) + " " + path + "\n" + data
}
