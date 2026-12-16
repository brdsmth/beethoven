package api_test

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brdsmth/beethoven/internal/api"
	"github.com/brdsmth/beethoven/internal/automation"
	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/github"
)

func TestProjectsConnectToRepositories(t *testing.T) {
	gh := fake.NewGitHub(t)
	gh.Install("acme/app", 1, true)
	gh.Install("acme/lib", 1, true)
	env := fake.NewEnv(t)
	client := github.New("")
	client.API, client.Web, client.DB, client.RetryWait = gh.URL, gh.URL, env.DB, time.Millisecond
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer((&api.Server{M: env.M, Auto: automation.New(env.M, log), GitHub: client, Log: log}).Handler())
	t.Cleanup(srv.Close)
	if _, err := client.RegisterApp(ctx, "manifest-code"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Connect(ctx, "oauth-code", "http://beethoven.test/github/authorized"); err != nil {
		t.Fatal(err)
	}
	project := func(repo, branch, script string) string {
		return `{"name":"P","repos":[{"repo":"` + repo + `","base_branch":"` + branch + `","id":999}],"setup_script":"` + script + `","overrides":{}}`
	}

	for repo, want := range map[string]string{"acme/typo": "can't reach acme/typo", "acme/app@gone": `no branch "gone"`} {
		name, branch, _ := strings.Cut(repo, "@")
		if code, out := do(t, "POST", srv.URL+"/api/environments", project(name, branch, "")); code != 400 || !strings.Contains(out["error"].(string), want) {
			t.Errorf("a project on %s: %d %v, want 400 mentioning %q", repo, code, out, want)
		}
	}

	code, out := do(t, "POST", srv.URL+"/api/environments", project("acme/app", "", ""))
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	saved := func() (string, int64) {
		e, err := env.DB.Environment(ctx, id)
		if err != nil || len(e.Repos) != 1 {
			t.Fatalf("project: %+v, %v", e, err)
		}
		return e.Repos[0].Repo, e.Repos[0].ID
	}
	want := gh.ID("acme/app")
	if name, got := saved(); name != "acme/app" || got != want {
		t.Errorf("saved %s with id %d, want GitHub's id %d, not the request's", name, got, want)
	}

	// GitHub being down, or the repository gone, doesn't stop other edits.
	gh.Fail("/repos/acme/app", 100)
	if code, out := do(t, "PUT", srv.URL+"/api/environments/"+id, project("acme/app", "", "make")); code != 200 {
		t.Errorf("editing the script during an outage: %d %v", code, out)
	}
	gh.Fail("/repos/acme/lib", 100)
	if code, out := do(t, "PUT", srv.URL+"/api/environments/"+id, project("acme/lib", "", "make")); code != 200 {
		t.Errorf("changing the repository during an outage: %d %v", code, out)
	}
	if name, got := saved(); name != "acme/lib" || got != 0 {
		t.Errorf("unconfirmed repository saved as %s with id %d", name, got)
	}
	gh.Fail("/repos/acme/app", 0)
	gh.Fail("/repos/acme/lib", 0)
	do(t, "PUT", srv.URL+"/api/environments/"+id, project("acme/lib", "", "make")) // the next save confirms it
	if _, got := saved(); got != gh.ID("acme/lib") {
		t.Errorf("id after the next save: %d", got)
	}

	gh.Rename("acme/app", "acme/platform")
	code, out = do(t, "GET", srv.URL+"/api/repos/acme/app?branch=main", "")
	if code != 200 || out["state"] != "ok" || out["name"] != "acme/platform" {
		t.Errorf("checking the old name: %d %v", code, out)
	}
	do(t, "PUT", srv.URL+"/api/environments/"+id, project("acme/app", "", ""))
	if name, got := saved(); name != "acme/platform" || got != want {
		t.Errorf("chosen by its old name: saved %s with id %d, want its current name and id %d", name, got, want)
	}
	if code, _ := do(t, "GET", srv.URL+"/api/repos/acme/app?branch=a..b", ""); code != 400 {
		t.Errorf("a malformed branch: %d", code)
	}
}
