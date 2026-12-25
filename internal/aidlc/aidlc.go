// Package aidlc reads where a piece of AI-DLC work is from the files AI-DLC
// keeps beside the code. It is the only place that knows their format, which
// is the pinned release's (see the ai-dlc capability). It never writes them:
// answers and approvals reach AI-DLC as a person's prompts.
package aidlc

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Script prints the files Parse reads. It runs in the repository.
//
//go:embed read.sh
var Script string

// The states of a stage.
const (
	Todo      = "todo"
	Current   = "current"
	Approval  = "approval" // done, waiting for a person to approve it
	Revising  = "revising" // changes were requested
	Completed = "done"
	Skipped   = "skipped"
)

// What work can ask of people.
const (
	Questions = "questions"
	Approve   = "approval"
	Reply     = "reply" // it stopped for a person without saying why in its files
)

// Work is one piece of work and where it is.
type Work struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Workflow string   `json:"workflow"`
	Phase    string   `json:"phase"`
	Stage    string   `json:"stage"`
	Complete bool     `json:"complete"`
	Stages   []Stage  `json:"stages"` // those the workflow includes
	Request  *Request `json:"request,omitempty"`
}

type Stage struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
	State string `json:"state"`
}

// Request is what the work waits for from a person.
type Request struct {
	Kind      string     `json:"kind"`
	Stage     string     `json:"stage"`
	Questions []Question `json:"questions,omitempty"`
	Documents []Document `json:"documents,omitempty"` // to review before approving
}

type Question struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Role    string   `json:"role,omitempty"` // who AI-DLC suggests answers
	Text    string   `json:"text"`
	Options []string `json:"options"`
}

type Document struct {
	Path string `json:"path"`
	Sum  string `json:"sum"` // of its content, to tell versions apart
}

// Sum is the Document.Sum of a content.
func Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

type file struct {
	path string
	data string
}

var (
	projectRe  = regexp.MustCompile(`(?m)^- \*\*Project\*\*: *(.*)$`)
	scopeRe    = regexp.MustCompile(`(?m)^- \*\*Scope\*\*: *(.*)$`)
	stageRe    = regexp.MustCompile(`(?m)^- \*\*Current Stage\*\*: *(.*)$`)
	phaseRe    = regexp.MustCompile(`^### (.+) PHASE\s*$`)
	checkRe    = regexp.MustCompile(`^- \[(.)\] ([a-z0-9-]+)(?: — (\w+))?`)
	questionRe = regexp.MustCompile(`^##+ (Q[\w.-]*?\d+)[.:]?\s+(?:\[([^\]]+)\]\s*)?(.*)$`)
	optionRe   = regexp.MustCompile(`^([A-Z])[.)] +(.+)$`)
	answerRe   = regexp.MustCompile(`^\[Answer\]:[ \t]*(.*)$`)
)

var states = map[string]string{" ": Todo, "-": Current, "?": Approval, "R": Revising, "x": Completed, "S": Skipped}

// proposed is new work whose plan a person has yet to agree. How AI-DLC put
// it to them is in the conversation.
func proposed(f file) (*Work, error) {
	var q struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(f.data), &q); err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	return &Work{Title: q.Text, Stages: []Stage{}, Request: &Request{Kind: Reply}}, nil
}

// Parse reads what Script printed. It returns nil when there is no work.
func Parse(out []byte) (*Work, error) {
	files, err := split(out)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	var rows []struct {
		Dir    string `json:"dirName"`
		Slug   string `json:"slug"`
		Status string `json:"status"`
	}
	var active string
	for _, f := range files {
		if strings.Contains(f.path, "/sessions/questions/") {
			return proposed(f)
		}
		switch path.Base(f.path) {
		case "intents.json":
			if err := json.Unmarshal([]byte(f.data), &rows); err != nil {
				return nil, fmt.Errorf("intents.json: %w", err)
			}
		case "active-intent":
			active = strings.TrimSpace(f.data)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	// The one it is on; else, as in a fresh clone, the latest unfinished.
	at := -1
	for i, r := range rows {
		if r.Dir == active {
			at = i
			break
		}
		if r.Status != "archived" && (at < 0 || r.Status != "complete" || rows[at].Status == "complete") {
			at = i
		}
	}
	if at < 0 {
		return nil, nil
	}
	row := rows[at]
	var state string
	var stageFiles []file
	for _, f := range files {
		switch {
		case !strings.Contains(f.path, "/"+row.Dir+"/"):
		case path.Base(f.path) == "aidlc-state.md":
			state = f.data
		default:
			stageFiles = append(stageFiles, f)
		}
	}
	if state == "" {
		return nil, fmt.Errorf("%s has no state file", row.Dir)
	}
	w := &Work{ID: row.Dir, Title: first(projectRe, state), Workflow: first(scopeRe, state), Stage: first(stageRe, state),
		Complete: row.Status == "complete"}
	if w.Title == "" || strings.HasPrefix(w.Title, "[") {
		w.Title = row.Slug
	}
	phase := ""
	for line := range strings.Lines(state) {
		line = strings.TrimRight(line, "\r\n")
		if m := phaseRe.FindStringSubmatch(line); m != nil {
			phase = strings.ToLower(m[1])
			continue
		}
		m := checkRe.FindStringSubmatch(line)
		if m == nil || phase == "" {
			continue
		}
		st, ok := states[m[1]]
		if !ok {
			return nil, fmt.Errorf("stage %s has an unknown state [%s]", m[2], m[1])
		}
		if m[2] == w.Stage {
			w.Phase = phase
		}
		if st == Todo && m[3] == "SKIP" {
			continue
		}
		w.Stages = append(w.Stages, Stage{ID: m[2], Phase: phase, State: st})
	}
	if len(w.Stages) == 0 {
		return nil, errors.New("the state file lists no stages")
	}
	if !w.Complete {
		w.Request = w.request(stageFiles)
	}
	return w, nil
}

func (w *Work) request(files []file) *Request {
	r := &Request{Kind: Reply, Stage: w.Stage}
	waiting := false
	for _, s := range w.Stages {
		waiting = waiting || s.ID == w.Stage && s.State == Approval
	}
	for _, f := range files {
		if strings.HasSuffix(f.path, "-questions.md") {
			r.Questions = append(r.Questions, open(f.data)...)
			continue
		}
		r.Documents = append(r.Documents, Document{Path: f.path, Sum: Sum([]byte(f.data))})
	}
	switch {
	case waiting:
		r.Kind, r.Questions = Approve, nil
	case len(r.Questions) > 0:
		r.Kind, r.Documents = Questions, nil
	default:
		r.Documents = nil
	}
	return r
}

// open is the questions of a questions file nobody has answered yet. A file
// can also only record a decision; that has no numbered questions.
func open(doc string) []Question {
	var out []Question
	var q *Question
	var text []string
	for line := range strings.Lines(doc) {
		line = strings.TrimSpace(line)
		if m := questionRe.FindStringSubmatch(line); m != nil {
			q, text = &Question{ID: m[1], Role: m[2], Title: m[3], Options: []string{}}, nil
			continue
		}
		if q == nil {
			continue
		}
		if m := answerRe.FindStringSubmatch(line); m != nil {
			if strings.TrimSpace(m[1]) == "" {
				q.Text = strings.TrimSpace(strings.Join(text, "\n"))
				out = append(out, *q)
			}
			q = nil
			continue
		}
		if m := optionRe.FindStringSubmatch(line); m != nil {
			if m[1] != "X" { // "Other": the form always offers it
				q.Options = append(q.Options, m[2])
			}
			continue
		}
		if len(q.Options) == 0 {
			text = append(text, line)
		}
	}
	return out
}

func first(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func split(out []byte) ([]file, error) {
	var files []file
	for len(out) > 0 {
		head, rest, ok := bytes.Cut(out, []byte("\n"))
		size, name, ok2 := strings.Cut(strings.TrimPrefix(string(head), "::file "), " ")
		n, err := strconv.Atoi(size)
		if !ok || !ok2 || err != nil || n < 0 || n > len(rest) || !bytes.HasPrefix(head, []byte("::file ")) {
			return nil, fmt.Errorf("unexpected output %.80q", head)
		}
		files = append(files, file{path: name, data: string(rest[:n])})
		out = rest[n:]
	}
	return files, nil
}
