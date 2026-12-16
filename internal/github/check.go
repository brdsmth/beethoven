package github

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// What Check found.
const (
	AccessOK           = "ok"
	AccessReadOnly     = "read_only"     // agents can clone it but not push
	AccessMissing      = "missing"       // it doesn't exist, or the person or the app can't see it
	AccessNoBranch     = "no_branch"     // the repository is fine; the branch doesn't exist
	AccessNotConnected = "not_connected" // the person has no GitHub to check it with
	AccessUnknown      = "unknown"       // GitHub couldn't be asked
)

// Access is whether agents working for a person can use a repository.
type Access struct {
	Repo          string `json:"repo"` // as asked
	State         string `json:"state"`
	Problem       string `json:"problem,omitempty"` // why it isn't ok
	FixURL        string `json:"fix_url,omitempty"` // where to fix that
	ID            int64  `json:"id,omitempty"`
	Name          string `json:"name,omitempty"` // its current name: another than Repo after a rename
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch,omitempty"`
}

// Broken reports whether no session could start on the repository.
func (a Access) Broken() bool { return a.State == AccessMissing || a.State == AccessNoBranch }

// unreachable means that a person, or the app for them, can't see a
// repository. GitHub doesn't say which, or whether it exists.
type unreachable struct{ msg, fix string }

func (e *unreachable) Error() string { return e.msg + ": " + e.fix }

// lookup finds a repository as tok sees it. GitHub redirects a renamed
// repository's old name, so FullName may differ from repo.
func (c *Client) lookup(ctx context.Context, tok, repo string) (repoJSON, error) {
	var r repoJSON
	err := c.call(ctx, tok, "GET", "/repos/"+repo, nil, &r)
	return r, err
}

// Check asks GitHub whether sessions of the person ctx acts for can work on
// repo, starting from branch ("" for its default): what starting one would
// find out only once its sandbox boots.
func (c *Client) Check(ctx context.Context, repo, branch string) Access {
	a := Access{Repo: repo}
	is := func(state, problem, fix string) Access {
		a.State, a.Problem, a.FixURL = state, problem, fix
		return a
	}
	unknown := func(err error) Access {
		return is(AccessUnknown, fmt.Sprintf("Couldn't check %s with GitHub: %v", repo, err), "")
	}
	cn, err := c.connection(ctx)
	if err != nil {
		return unknown(err)
	}
	tok, err := c.bearer(ctx)
	switch {
	case errors.Is(err, ErrNotConnected) || (err == nil && tok == ""):
		return is(AccessNotConnected, "Connect your GitHub account to work on "+repo, "/#/settings/github")
	case err != nil:
		return is(AccessNotConnected, err.Error(), "/#/settings/github")
	}

	var r repoJSON
	var inst int64
	if cn != nil {
		inst, r, err = c.installation(ctx, cn, repo)
	} else if r, err = c.lookup(ctx, tok, repo); isNotFound(err) {
		err = &unreachable{msg: fmt.Sprintf("Beethoven's GitHub token can't reach %s. Check the name, and that the token has access to it", repo)}
	}
	var u *unreachable
	if errors.As(err, &u) {
		return is(AccessMissing, u.msg, u.fix)
	}
	if err != nil {
		return unknown(err)
	}
	a.ID, a.Name, a.Private, a.DefaultBranch = r.ID, r.FullName, r.Private, r.DefaultBranch

	if branch != "" {
		var b struct {
			Name string `json:"name"`
		}
		err := c.call(ctx, tok, "GET", "/repos/"+r.FullName+"/branches/"+url.PathEscape(branch), nil, &b)
		switch {
		case isNotFound(err):
			return is(AccessNoBranch, fmt.Sprintf("%s has no branch %q", r.FullName, branch), "")
		case err != nil:
			return unknown(err)
		case b.Name != branch: // GitHub redirects renamed branches; git doesn't
			return is(AccessNoBranch, fmt.Sprintf("%s's branch %q is now called %q", r.FullName, branch, b.Name), "")
		}
	}
	switch {
	case r.Archived:
		return is(AccessReadOnly, r.FullName+" is archived: agents can read it but not push", "")
	case cn != nil && inst == 0:
		return is(AccessReadOnly, "The GitHub App isn't installed on "+r.FullName+" for you: agents can read it but not push", c.InstallURL(cn.app))
	case r.readOnly():
		who := "Beethoven's GitHub token"
		if cn != nil {
			who = "@" + cn.acct.Login
		}
		return is(AccessReadOnly, who+" can't push to "+r.FullName+": agents can read it but not push", "")
	}
	return is(AccessOK, "", "")
}
