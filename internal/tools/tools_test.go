package tools_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/brdsmth/beethoven/internal/event"
	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
	"github.com/brdsmth/beethoven/internal/tools"
)

var ctx = context.Background()

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, url, token string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer{token}}, MaxRetries: -1}, nil)
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

func TestTools(t *testing.T) {
	env := fake.NewEnv(t)
	srv := httptest.NewServer(tools.Handler(env.M))
	defer srv.Close()

	parent, p, err := env.M.Submit(ctx, session.Request{Prompt: "parent", Repos: []store.RepoRef{{Repo: "acme/app"}}, Source: "test",
		Author: store.Author{Name: "Jane", Email: "jane@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connect(t, srv.URL, "bogus.token"); err == nil {
		t.Fatal("connected with a bad token")
	}
	cs, err := connect(t, srv.URL, env.M.Token(parent.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if want := []string{"add_capability", "add_labels", "comment", "create_pull_request", "follow", "get_session", "list_capabilities", "list_sessions",
		"pull_request_status", "read_terminal", "run_in_terminal", "send_prompt", "show_file", "spawn_session", "stop_session", "type_in_terminal", "unfollow"}; !slices.Equal(names, want) {
		t.Errorf("tools = %v", names)
	}

	out, isErr := call(t, cs, "spawn_session", map[string]any{"prompt": "do the child part", "title": "child"})
	childID := regexp.MustCompile(`child session (\w+)`).FindStringSubmatch(out)
	if isErr || childID == nil {
		t.Fatalf("spawn_session = %q (error=%v)", out, isErr)
	}
	child, _ := env.M.Session(ctx, childID[1])
	if child.ParentID != parent.ID || child.Repos[0].Repo != "acme/app" || child.Author.Name != "Jane" {
		t.Errorf("child = %+v", child)
	}

	out, _ = call(t, cs, "get_session", map[string]any{"session_id": child.ID, "wait_seconds": 5})
	var got struct {
		Status  string
		Prompts []struct{ Status, Result string } `json:"recent_prompts"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("get_session output %q: %v", out, err)
	}
	if got.Status != "done" || len(got.Prompts) != 1 || got.Prompts[0].Result != "finished turn 1" {
		t.Errorf("get_session = %+v", got)
	}

	if out, _ := call(t, cs, "list_sessions", nil); !strings.Contains(out, child.ID) {
		t.Errorf("list_sessions = %q", out)
	}
	if out, isErr := call(t, cs, "send_prompt", map[string]any{"session_id": child.ID, "prompt": "more"}); isErr {
		t.Errorf("send_prompt = %q", out)
	}

	// Only direct children are reachable.
	stranger, _, _ := env.M.Submit(ctx, session.Request{Prompt: "unrelated", Source: "test"})
	for _, tool := range []string{"get_session", "send_prompt", "stop_session"} {
		if out, isErr := call(t, cs, tool, map[string]any{"session_id": stranger.ID, "prompt": "x"}); !isErr {
			t.Errorf("%s on a non-child succeeded: %q", tool, out)
		}
	}

	fake.WaitFor(t, "parent prompt done", func() bool { q, _ := env.DB.Prompt(ctx, p.ID); return q.Status == store.Done })
	out, isErr = call(t, cs, "create_pull_request", map[string]any{"title": "Add things", "body": "Body"})
	if isErr || !strings.Contains(out, "https://github.com/acme/app/pull/1") {
		t.Errorf("create_pull_request = %q (error=%v)", out, isErr)
	}

	if out, isErr := call(t, cs, "pull_request_status", nil); isErr || !strings.Contains(out, "No pull request") {
		t.Errorf("pull_request_status without one = %q (error=%v)", out, isErr)
	}
	yes := true
	env.SCM.Status = &session.PRStatus{URL: "https://github.com/acme/app/pull/1", Number: 1, State: "open", Mergeable: &yes,
		MergeableState: "clean", Checks: []session.Check{{Name: "test", Status: "completed", Conclusion: "success"}}}
	out, isErr = call(t, cs, "pull_request_status", nil)
	var st session.PRStatus
	if err := json.Unmarshal([]byte(out), &st); isErr || err != nil || st.Mergeable == nil || !*st.Mergeable || len(st.Checks) != 1 {
		t.Errorf("pull_request_status = %q (error=%v)", out, isErr)
	}
	if out, isErr := call(t, cs, "comment", map[string]any{"number": 7, "body": "Fixed in the PR."}); isErr || !strings.Contains(out, "issuecomment") {
		t.Errorf("comment = %q (error=%v)", out, isErr)
	}
	if out, isErr := call(t, cs, "add_labels", map[string]any{"number": 7, "labels": []string{"agent-done"}}); isErr {
		t.Errorf("add_labels = %q", out)
	}
	if out, isErr := call(t, cs, "comment", map[string]any{"repo": "acme/other", "number": 7, "body": "x"}); !isErr {
		t.Errorf("commented outside the session's repositories: %q", out)
	}
	if got := event.Unmark(strings.Join(env.SCM.Comments, "|")) + "|" + strings.Join(env.SCM.Labeled, "|"); got != "acme/app#7: Fixed in the PR.|acme/app#7: agent-done" {
		t.Errorf("host saw %q", got)
	}
	if p, ok := event.Marked(env.SCM.Comments[0]); !ok || p.SessionID == "" {
		t.Errorf("the comment doesn't name its session: %q", env.SCM.Comments[0])
	}
	if out, isErr := call(t, cs, "follow", map[string]any{"number": 9}); isErr || !strings.Contains(out, "Following #9") {
		t.Errorf("follow = %q", out)
	}
	if out, isErr := call(t, cs, "unfollow", map[string]any{"number": 9}); isErr {
		t.Errorf("unfollow = %q", out)
	}
}

func TestTerminalTools(t *testing.T) {
	env := fake.NewEnv(t)
	srv := httptest.NewServer(tools.Handler(env.M))
	defer srv.Close()
	s, _, err := env.M.Submit(ctx, session.Request{Prompt: "hello", Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	cs, err := connect(t, srv.URL, env.M.Token(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for _, c := range []struct {
		tool  string
		args  map[string]any
		want  string
		isErr bool
	}{
		{"read_terminal", nil, "no terminal is open", true},
		{"run_in_terminal", map[string]any{"command": "echo hi"}, "hi\n\n[exit code 0]", false},
		{"run_in_terminal", map[string]any{"command": "false"}, "[exit code 1]", false},
		{"run_in_terminal", map[string]any{"command": "serve", "wait_seconds": 0, "terminal": "server"}, "[still running after 0s", false},
		{"run_in_terminal", map[string]any{"command": "echo hi", "terminal": "server"}, "name another terminal", true},
		{"type_in_terminal", map[string]any{"terminal": "server", "key": "ctrl-c"}, "exit code was 130", false},
		{"type_in_terminal", map[string]any{"key": "hyper"}, "unknown key", true},
		{"read_terminal", map[string]any{"terminal": "nope"}, "there is main, server", true},
	} {
		if out, isErr := call(t, cs, c.tool, c.args); isErr != c.isErr || !strings.Contains(out, c.want) {
			t.Errorf("%s %v = %q (error=%v), want %q", c.tool, c.args, out, isErr, c.want)
		}
	}
}

func TestCapabilityTools(t *testing.T) {
	env := fake.NewEnv(t)
	env.Box.Suggest = []string{"expo"}
	srv := httptest.NewServer(tools.Handler(env.M))
	defer srv.Close()
	if err := env.DB.SetSecret(ctx, "", "EXPO_TOKEN", "expo-secret"); err != nil {
		t.Fatal(err)
	}
	s, p, err := env.M.Submit(ctx, session.Request{Prompt: "parent", Repos: []store.RepoRef{{Repo: "acme/app"}}, Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	fake.WaitFor(t, "prompt done", func() bool { q, _ := env.DB.Prompt(ctx, p.ID); return q.Status == store.Done })
	cs, err := connect(t, srv.URL, env.M.Token(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	out, isErr := call(t, cs, "add_capability", map[string]any{"id": "expo"})
	if isErr || !strings.Contains(out, "~/.claude/skills/expo/SKILL.md") || !strings.Contains(out, "commit that file") {
		t.Errorf("add_capability = %q (error=%v)", out, isErr)
	}
	if out, isErr := call(t, cs, "add_capability", map[string]any{"id": "cobol"}); !isErr {
		t.Errorf("an unknown capability was added: %q", out)
	}

	out, _ = call(t, cs, "list_capabilities", nil)
	var list []struct {
		ID                 string
		Enabled, Suggested bool
		Secrets            []struct {
			Name string
			Set  bool
		}
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("list_capabilities = %q: %v", out, err)
	}
	for _, c := range list {
		switch c.ID {
		case "expo":
			if !c.Enabled || c.Suggested || len(c.Secrets) != 1 || !c.Secrets[0].Set {
				t.Errorf("expo = %+v; want it enabled, no longer suggested, with EXPO_TOKEN set", c)
			}
		case "go":
			if c.Enabled || c.Suggested {
				t.Errorf("go = %+v", c)
			}
		}
	}
	if strings.Contains(out, "expo-secret") {
		t.Error("list_capabilities shows a secret's value")
	}
}
