package github_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/github"
)

func TestCheckSaysWhatASessionWouldFind(t *testing.T) {
	gh := fake.NewGitHub(t)
	gh.Install("acme/app", 1, true)
	gh.Install("acme/docs", 1, true)
	gh.SetReadOnly("acme/docs")
	gh.Install("other/secret", 2, false)
	gh.SetPublic("torvalds/linux")
	gh.SetBranch("acme/app", "release/2", "release/2")
	gh.SetBranch("acme/app", "master", "main")
	c := connected(t, gh)
	install := gh.URL + "/apps/beethoven-test/installations/new"

	for _, tt := range []struct{ repo, branch, state, problem, fix string }{
		{"acme/app", "", github.AccessOK, "", ""},
		{"acme/app", "release/2", github.AccessOK, "", ""},
		{"acme/app", "nope", github.AccessNoBranch, `no branch "nope"`, ""},
		{"acme/app", "master", github.AccessNoBranch, `now called "main"`, ""},
		{"acme/typo", "", github.AccessMissing, "can't reach acme/typo as @octo", install},
		{"other/secret", "", github.AccessMissing, "can't reach other/secret", install},
		{"torvalds/linux", "", github.AccessReadOnly, "isn't installed on torvalds/linux", install},
		{"acme/docs", "", github.AccessReadOnly, "@octo can't push to acme/docs", ""},
	} {
		a := c.Check(ctx, tt.repo, tt.branch)
		if a.State != tt.state || !strings.Contains(a.Problem, tt.problem) || (a.Problem == "") != (tt.problem == "") || a.FixURL != tt.fix {
			t.Errorf("%s@%s: %+v", tt.repo, tt.branch, a)
		}
		// What it says agrees with what booting a sandbox runs into.
		if _, err := c.Token(ctx, tt.repo); (err != nil) != (a.State == github.AccessMissing) {
			t.Errorf("%s is %s, but its token: %v", tt.repo, a.State, err)
		}
	}
	if !slices.Equal(gh.MintedRead, []string{"docs"}) {
		t.Errorf("read-only tokens for %v, want the one repository the user can't push to", gh.MintedRead)
	}
}

func TestCheckWithATokenOrWithoutGitHub(t *testing.T) {
	gh := fake.NewGitHub(t)
	c := client(t, gh) // its token, "pat", is refused
	if a := c.Check(ctx, "acme/app", ""); a.State != github.AccessUnknown || a.Broken() {
		t.Errorf("with a refused token: %+v", a)
	}
	none := client(t, gh)
	none.EnvApp, _ = github.ParseApp(gh.AppJSON())
	if _, err := none.Connect(ctx, "oauth-code", "http://x/github/authorized"); err != nil {
		t.Fatal(err)
	}
	ann := withoutGitHub(t, none)
	if a := none.Check(ann, "acme/app", ""); a.State != github.AccessNotConnected || a.FixURL == "" || a.Broken() {
		t.Errorf("for someone who hasn't connected: %+v", a)
	}
}

func TestRenamedRepositoryKeepsWorking(t *testing.T) {
	gh := fake.NewGitHub(t)
	gh.Install("acme/app", 1, true)
	c := connected(t, gh)
	id := c.Check(ctx, "acme/app", "").ID
	gh.Rename("acme/app", "acme/platform")

	a := c.Check(ctx, "acme/app", "main")
	if a.State != github.AccessOK || a.Name != "acme/platform" || a.ID != id || id == 0 {
		t.Errorf("under its old name: %+v, want id %d", a, id)
	}
	if tok, err := c.Token(ctx, "acme/app"); err != nil || tok == "" {
		t.Errorf("token under its old name: %q, %v", tok, err)
	}
}

func TestListingSurvivesOutagesAndSuspensions(t *testing.T) {
	gh := fake.NewGitHub(t)
	gh.Install("acme/app", 1, true)
	gh.Install("gone/app", 2, true)
	gh.Suspend(2)
	c := connected(t, gh)
	c.RetryWait = time.Millisecond

	gh.Fail("/user/installations/1/repositories", 2)
	repos, err := c.Repos(ctx)
	if err != nil || len(repos) != 1 || repos[0].Repo != "acme/app" {
		t.Fatalf("with a suspended installation and a brief outage: %v, %v", repos, err)
	}
	if st := c.Status(ctx); len(st.Installations) != 2 || st.Installations[0].Suspended == st.Installations[1].Suspended {
		t.Errorf("status doesn't say which is suspended: %+v", st.Installations)
	}

	gh.Install("acme/new", 1, true)
	if repos, _ := c.Repos(ctx); len(repos) != 1 {
		t.Errorf("not cached: %v", repos)
	}
	c.ForgetRepos()
	if repos, _ := c.Repos(ctx); len(repos) != 2 {
		t.Errorf("after ForgetRepos: %v", repos)
	}

	gh.Fail("/user/installations/1/repositories", 3)
	c.ForgetRepos()
	if repos, err := c.Repos(ctx); err == nil || errors.Is(err, github.ErrNotConnected) {
		t.Errorf("a lasting outage looks like an empty list: %v, %v", repos, err)
	}
	gh.Fail("/repos/acme/app", 3)
	if a := c.Check(ctx, "acme/app", ""); a.State != github.AccessUnknown || a.Broken() {
		t.Errorf("checking during an outage: %+v", a)
	}
}
