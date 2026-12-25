package session

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/brdsmth/beethoven/internal/agent"
	"github.com/brdsmth/beethoven/internal/sandbox"
	"github.com/brdsmth/beethoven/internal/store"
)

// With Config.AgentURL set, the agent is defined in Mastra, which drives its
// turns (see orchestrator/src/mastra/agents). The agent itself still runs in
// the session's sandbox: for each turn Mastra gets a key, good for starting
// one process there. Beethoven adds what the process needs that Mastra has
// no business knowing (the sign-in, secrets and tool tokens), and reads its
// output as it passes through.

// AgentProcessPath is where Mastra starts a turn's process, by its key.
const AgentProcessPath = "/agent/processes/{key}"

// agentTurn is a turn Mastra has been asked to run.
type agentTurn struct {
	run     func(ctx context.Context, args []string, stdin *os.File, stdout io.Writer) (int, error)
	once    sync.Once
	started chan struct{}
	done    chan struct{}
	code    int
	err     error
}

// agentRequest is what Mastra's turn route takes.
type agentRequest struct {
	Key          string           `json:"key"`
	Prompt       string           `json:"prompt"`
	Dir          string           `json:"dir"`
	Background   string           `json:"background"`
	Instructions string           `json:"instructions"`
	Model        string           `json:"model,omitempty"`
	Effort       string           `json:"effort,omitempty"`
	Resume       string           `json:"resume,omitempty"`
	Session      agentRequestInfo `json:"session"`
}

type agentRequestInfo struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	PromptID string `json:"prompt_id"`
	Source   string `json:"source"`
	Stage    string `json:"stage,omitempty"`
}

// runMastra has Mastra run a turn, whose process writes to stdout and stderr.
func (r *runner) runMastra(ctx context.Context, box string, p store.Prompt, t agent.Turn, eff Effective,
	env map[string]string, stdout, stderr io.Writer) (int, error) {
	s := r.snapshot()
	at := &agentTurn{started: make(chan struct{}), done: make(chan struct{})}
	at.run = func(ctx context.Context, args []string, stdin *os.File, out io.Writer) (int, error) {
		return r.m.box.Exec(ctx, box, sandbox.Cmd{Args: append(append([]string{"claude"}, args...), agent.MCPArgs(t)...),
			Env: env, Dir: Workdir(s), Stdin: stdin, Stdout: io.MultiWriter(stdout, out), Stderr: stderr})
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	key := hex.EncodeToString(raw)
	r.m.agentTurns.Store(key, at)
	defer r.m.agentTurns.Delete(key)

	in := agentRequest{Key: key, Prompt: t.Prompt, Dir: Workdir(s), Background: background(s, eff), Instructions: eff.Instructions,
		Model: t.Model, Effort: t.Effort, Resume: t.Resume,
		Session: agentRequestInfo{ID: s.ID, Title: s.Title, PromptID: p.ID, Source: p.Source}}
	if s.Work != nil {
		in.Session.Stage = s.Work.Stage
	}
	err := r.m.askMastra(ctx, in)

	// The request ends after its process does, or because it can't go on;
	// then nobody can start one any more.
	at.once.Do(func() { at.err = errors.New("no process was started") })
	select {
	case <-at.started:
		<-at.done
		var refused mastraError
		if err != nil && !errors.As(err, &refused) && ctx.Err() == nil {
			return at.code, fmt.Errorf("lost Mastra during the turn: %w", err)
		}
		return at.code, at.err // what went wrong in the agent is in its output
	default:
	}
	if err == nil {
		err = at.err
	}
	return -1, fmt.Errorf("Mastra could not run the agent: %w", err)
}

// mastraError is a turn Mastra says failed.
type mastraError string

func (e mastraError) Error() string { return string(e) }

// askMastra asks for a turn and waits for its outcome.
func (m *Manager) askMastra(ctx context.Context, in agentRequest) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	var res *http.Response
	for deadline := time.Now().Add(m.cfg.AgentWait); ; {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.cfg.AgentURL, "/")+"/beethoven/turns", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if m.cfg.AgentToken != "" {
			req.Header.Set("Authorization", "Bearer "+m.cfg.AgentToken)
		}
		res, err = http.DefaultClient.Do(req)
		if err == nil {
			break
		}
		// Not connected: it can't have started anything.
		var op *net.OpError
		if !errors.As(err, &op) || op.Op != "dial" || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	defer res.Body.Close()
	var last []byte
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if b := bytes.TrimSpace(lines.Bytes()); len(b) > 0 {
			last = bytes.Clone(b)
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(last, &out) != nil {
		return fmt.Errorf("unexpected answer (%s)", res.Status)
	}
	if !out.OK {
		return mastraError(firstOf(out.Error, res.Status))
	}
	return nil
}

// AgentProcess runs a turn's process for whoever holds its key: the request
// body is a line with its arguments, then its input; the response is its
// output, and the Exit-Code trailer how it ended. Dropping the request ends
// the process.
func (m *Manager) AgentProcess(w http.ResponseWriter, req *http.Request) {
	v, ok := m.agentTurns.Load(req.PathValue("key"))
	if !ok {
		http.Error(w, "no such turn", http.StatusNotFound)
		return
	}
	at, first := v.(*agentTurn), false
	at.once.Do(func() { first = true; close(at.started) })
	if !first {
		http.Error(w, "this turn's process was already started", http.StatusConflict)
		return
	}
	defer close(at.done)
	fail := func(code int, err error) {
		at.code, at.err = -1, err
		http.Error(w, err.Error(), code)
	}
	in := bufio.NewReader(req.Body)
	rc := http.NewResponseController(w)
	if err := rc.EnableFullDuplex(); err != nil {
		fail(http.StatusInternalServerError, err)
		return
	}
	var how struct {
		Args []string `json:"args"`
	}
	line, err := in.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(line, &how)
	}
	if err != nil {
		fail(http.StatusBadRequest, fmt.Errorf("arguments: %w", err))
		return
	}
	// A pipe of its own, so that a process that ends early doesn't wait for
	// input that never comes.
	pr, pw, err := os.Pipe()
	if err != nil {
		fail(http.StatusInternalServerError, err)
		return
	}
	defer pr.Close()
	go func() {
		io.Copy(pw, in)
		pw.Close()
	}()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	rc.Flush()
	at.code, at.err = at.run(req.Context(), how.Args, pr, flusher{w, rc})
	w.Header().Set(http.TrailerPrefix+"Exit-Code", strconv.Itoa(at.code))
}

type flusher struct {
	w  io.Writer
	rc *http.ResponseController
}

// Write never fails: the output matters to Beethoven even if Mastra is gone,
// which ends the process by its context.
func (f flusher) Write(p []byte) (int, error) {
	if _, err := f.w.Write(p); err == nil {
		f.rc.Flush()
	}
	return len(p), nil
}
