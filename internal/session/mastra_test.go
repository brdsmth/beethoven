package session_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
)

type turnRequest struct {
	Key, Prompt, Dir, Background, Instructions, Model, Resume string
	Session                                                   struct{ ID, Source string }
}

// mastra is a stand-in for the orchestrator: run answers each turn, given a
// way to start the turn's process, which returns its response.
func mastra(t *testing.T, run func(w http.ResponseWriter, in turnRequest, start func() *http.Response)) (*fake.Env, *[]turnRequest) {
	t.Helper()
	var env *fake.Env
	var got []turnRequest
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+session.AgentProcessPath, func(w http.ResponseWriter, r *http.Request) { env.M.AgentProcess(w, r) })
	beethoven := httptest.NewServer(mux)
	t.Cleanup(beethoven.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sesame" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var in turnRequest
		json.NewDecoder(r.Body).Decode(&in)
		got = append(got, in)
		run(w, in, func() *http.Response {
			args := []string{"--output-format", "stream-json"}
			if in.Resume != "" {
				args = append(args, "--resume", in.Resume)
			}
			first, _ := json.Marshal(map[string]any{"args": args})
			req, _ := http.NewRequestWithContext(r.Context(), "POST", beethoven.URL+"/agent/processes/"+in.Key, strings.NewReader(string(first)+"\n"+in.Prompt))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return &http.Response{Body: http.NoBody}
			}
			return res
		})
	}))
	t.Cleanup(srv.Close)
	env = fake.NewEnv(t, func(c *session.Config) {
		c.AgentURL, c.AgentToken, c.AgentWait = srv.URL, "sesame", 50*time.Millisecond
	})
	return env, &got
}

func TestMastraRunsTheAgentInTheSandbox(t *testing.T) {
	var out []byte
	var codes []string
	env, got := mastra(t, func(w http.ResponseWriter, in turnRequest, start func() *http.Response) {
		res := start()
		out, _ = io.ReadAll(res.Body)
		codes = append(codes, res.Trailer.Get("Exit-Code"))
		if again := start(); again.StatusCode != http.StatusConflict {
			t.Errorf("a second process: %d", again.StatusCode)
		}
		io.WriteString(w, "\n\n"+`{"ok":true}`+"\n")
	})
	s, p := submit(t, env, "hello")
	p = waitStatus(t, env, p.ID, store.Done)
	if p.Result != "finished turn 1" || p.CostUSD != 0.25 {
		t.Fatalf("prompt = %+v", p)
	}
	if !strings.Contains(string(out), "finished turn 1") || codes[0] != "0" {
		t.Fatalf("Mastra saw %q, exit %v", out, codes)
	}
	// The process has the session's tools; Mastra never sees their token.
	args := strings.Join(env.Box.Turns[0].Args, " ")
	if !strings.HasPrefix(args, "claude --output-format stream-json --mcp-config ") || !strings.Contains(args, "Bearer ") {
		t.Fatalf("args = %s", args)
	}
	in := (*got)[0]
	if in.Prompt != "hello" || in.Session.ID != s.ID || !strings.HasPrefix(in.Background, "# BACKGROUND") || strings.Contains(in.Background, "# GENERAL") {
		t.Fatalf("request = %+v", in)
	}
	if types := eventTypes(t, env, s.ID); !slices.Contains(types, "tool") || !slices.Contains(types, "text") {
		t.Fatalf("events = %v", types)
	}

	p, err := env.M.Enqueue(ctx, s.ID, session.PromptInput{Content: "more", Author: jane, Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if p = waitStatus(t, env, p.ID, store.Done); p.Result != "finished turn 2" || (*got)[1].Resume == "" {
		t.Fatalf("follow-up = %+v, resumed %q", p, (*got)[1].Resume)
	}
	// Its conversation lost, it starts a new one, as without Mastra.
	env.Box.ForgetConversations()
	p, _ = env.M.Enqueue(ctx, s.ID, session.PromptInput{Content: "again", Author: jane, Source: "test"})
	if p = waitStatus(t, env, p.ID, store.Done); len(*got) != 4 || (*got)[3].Resume != "" {
		t.Fatalf("after losing the conversation: %+v", (*got)[2:])
	}

	if res := (func() int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/agent/processes/x", nil)
		r.SetPathValue("key", in.Key)
		env.M.AgentProcess(w, r)
		return w.Code
	})(); res != http.StatusNotFound {
		t.Fatalf("a finished turn's key: %d", res)
	}
}

func TestMastraTurnsFailClearly(t *testing.T) {
	for name, c := range map[string]struct {
		run    func(w http.ResponseWriter, in turnRequest, start func() *http.Response)
		prompt string
		want   string
	}{
		"refused": {func(w http.ResponseWriter, _ turnRequest, _ func() *http.Response) {
			w.WriteHeader(400)
			io.WriteString(w, `{"ok":false,"error":"no such model"}`)
		}, "hello", "Mastra could not run the agent: no such model"},
		"never started": {func(w http.ResponseWriter, _ turnRequest, _ func() *http.Response) {
			io.WriteString(w, `{"ok":true}`)
		}, "hello", "no process was started"},
		"the agent failed": {func(w http.ResponseWriter, _ turnRequest, start func() *http.Response) {
			io.ReadAll(start().Body)
			io.WriteString(w, `{"ok":false,"error":"something Mastra made of it"}`)
		}, "please fail", "simulated failure"},
		"Mastra died": {func(w http.ResponseWriter, _ turnRequest, start func() *http.Response) {
			start() // and hang up on both
			panic(http.ErrAbortHandler)
		}, "block", "lost Mastra during the turn"},
	} {
		t.Run(name, func(t *testing.T) {
			env, _ := mastra(t, c.run)
			_, p := submit(t, env, c.prompt)
			if p = waitStatus(t, env, p.ID, store.Failed); !strings.Contains(p.Error, c.want) {
				t.Fatalf("error = %q, want %q", p.Error, c.want)
			}
		})
	}
	t.Run("not running", func(t *testing.T) {
		env := fake.NewEnv(t, func(c *session.Config) { c.AgentURL, c.AgentWait = "http://127.0.0.1:1", 50*time.Millisecond })
		_, p := submit(t, env, "hello")
		if p = waitStatus(t, env, p.ID, store.Failed); !strings.Contains(p.Error, "Mastra could not run the agent") {
			t.Fatalf("error = %q", p.Error)
		}
	})
}

func TestStoppingATurnMastraRuns(t *testing.T) {
	env, _ := mastra(t, func(w http.ResponseWriter, _ turnRequest, start func() *http.Response) {
		io.ReadAll(start().Body)
	})
	s, p := submit(t, env, "block")
	fake.WaitFor(t, "agent", func() bool { return slices.Contains(eventTypes(t, env, s.ID), "tool.result") })
	if err := env.M.Stop(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, env, p.ID, store.Cancelled)
}
