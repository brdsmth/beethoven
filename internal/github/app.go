package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/brdsmth/beethoven/internal/store"
)

// App is a GitHub App's credentials, in the form GitHub's app manifest
// conversion returns them.
type App struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name,omitempty"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
	PEM           string `json:"pem"` // the private key
	HTMLURL       string `json:"html_url,omitempty"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`

	key *rsa.PrivateKey
}

// ParseApp reads an app's credentials from JSON.
func ParseApp(b []byte) (*App, error) {
	var a App
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("github app: %w", err)
	}
	if a.ID == 0 || a.Slug == "" || a.ClientID == "" || a.ClientSecret == "" || a.PEM == "" {
		return nil, errors.New("github app: id, slug, client_id, client_secret and pem are required")
	}
	block, _ := pem.Decode([]byte(a.PEM))
	if block == nil {
		return nil, errors.New("github app: pem holds no private key")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		a.key = k
		return &a, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("github app: private key: %w", err)
	}
	var ok bool
	if a.key, ok = k.(*rsa.PrivateKey); !ok {
		return nil, errors.New("github app: the private key is not an RSA key")
	}
	return &a, nil
}

// LoadApp reads a preconfigured app: its JSON, or the path of a file
// holding it.
func LoadApp(v string) (*App, error) {
	b := []byte(v)
	if !strings.HasPrefix(strings.TrimSpace(v), "{") {
		var err error
		if b, err = os.ReadFile(v); err != nil {
			return nil, err
		}
	}
	return ParseApp(b)
}

// App returns the GitHub App the server acts as and where it comes from,
// "environment" or "settings"; nil if there is none.
func (c *Client) App(ctx context.Context) (*App, string) {
	if c.EnvApp != nil {
		return c.EnvApp, "environment"
	}
	if c.DB == nil {
		return nil, ""
	}
	creds, err := c.DB.Credentials(ctx)
	raw := creds[store.GitHubAppCredential]
	if err != nil || raw == "" {
		return nil, ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parsedRaw != raw {
		app, err := ParseApp([]byte(raw))
		if err != nil {
			return nil, ""
		}
		c.parsed, c.parsedRaw = app, raw
	}
	return c.parsed, "settings"
}

func (a *App) raw() string {
	b, _ := json.Marshal(a)
	return string(b)
}

// InstallURL is where a person installs the app on their repositories.
func (c *Client) InstallURL(app *App) string {
	return c.web() + "/apps/" + app.Slug + "/installations/new"
}

// Manifest describes the GitHub App a server registers for itself. base is
// the server's URL as the browser reaches it: GitHub returns the browser
// there after each step. Any account can install a public app; a private
// one only the account that owns it.
func Manifest(base string, public bool) map[string]any {
	suffix := make([]byte, 3)
	rand.Read(suffix)
	m := map[string]any{
		"name":            "Beethoven " + hex.EncodeToString(suffix), // app names are unique across GitHub
		"url":             "https://github.com/brdsmth/beethoven",
		"description":     "Background coding agents: clones repositories, pushes work branches and opens pull requests.",
		"redirect_url":    base + "/github/created",
		"callback_urls":   []string{base + "/github/authorized"},
		"setup_url":       base + "/github/installed",
		"setup_on_update": true,
		"public":          public,
		"default_permissions": map[string]string{
			"contents":      "write", // clone and push
			"pull_requests": "write",
			"workflows":     "write", // push changes to .github/workflows
			"metadata":      "read",
			// Start new projects. Unlike administration, it allows nothing
			// else, and the app gets access to the repositories it creates.
			"repository_creation": "write",
			// Events for automations: issues, pull requests, comments and CI.
			"issues":  "write", // and comment and label as the person
			"checks":  "read",
			"actions": "read",
		},
		"default_events": WebhookEvents,
	}
	// GitHub delivers events only to an address it can reach.
	if strings.HasPrefix(base, "https://") {
		m["hook_attributes"] = map[string]any{"url": base + "/webhooks/github", "active": true}
	}
	return m
}

// ManifestURL is where the browser posts the manifest: to register the app
// under the person's own account, or under org.
func (c *Client) ManifestURL(org, state string) string {
	u := c.web() + "/settings/apps/new"
	if org != "" {
		u = c.web() + "/organizations/" + url.PathEscape(org) + "/settings/apps/new"
	}
	return u + "?state=" + url.QueryEscape(state)
}

// RegisterApp completes the manifest flow: it trades the code GitHub sent
// back for the new app's credentials and stores them.
func (c *Client) RegisterApp(ctx context.Context, code string) (*App, error) {
	var raw json.RawMessage
	if err := c.call(ctx, "", "POST", "/app-manifests/"+url.PathEscape(code)+"/conversions", nil, &raw); err != nil {
		return nil, err
	}
	app, err := ParseApp(raw)
	if err != nil {
		return nil, err
	}
	return app, c.DB.SetCredential(ctx, store.GitHubAppCredential, app.raw())
}

// ForgetApp removes an app registered here, and its accounts. The app
// itself remains on GitHub.
func (c *Client) ForgetApp(ctx context.Context) error {
	app, source := c.App(ctx)
	if source != "settings" {
		return fmt.Errorf("%w: only an app registered from this server can be removed here", store.ErrInvalid)
	}
	if err := c.DB.DeleteGitHubAccounts(ctx, app.ID, 0); err != nil {
		return err
	}
	return c.DB.SetCredential(ctx, store.GitHubAppCredential, "")
}

// jwt authenticates as the app itself, for ten minutes.
func (a *App) jwt() (string, error) {
	enc := base64.RawURLEncoding
	iss := a.ClientID
	if iss == "" {
		iss = strconv.FormatInt(a.ID, 10)
	}
	now := time.Now()
	claims, _ := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": iss})
	signed := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signed + "." + enc.EncodeToString(sig), nil
}

type minted struct {
	token   string
	expires time.Time
}

// repoToken returns an installation token for one repository, limited to
// reading when the connected person can't push to it themselves. A public
// repository the app isn't installed on is cloned without a token.
func (c *Client) repoToken(ctx context.Context, cn *conn, repo string) (string, error) {
	key := fmt.Sprintf("%d:%d:%s", cn.app.ID, cn.acct.ID, strings.ToLower(repo))
	c.mu.Lock()
	m, ok := c.minted[key]
	c.mu.Unlock()
	if ok && time.Until(m.expires) > 10*time.Minute {
		return m.token, nil
	}
	id, r, err := c.installation(ctx, cn, repo)
	if err != nil || id == 0 {
		return "", err
	}
	jwt, err := cn.app.jwt()
	if err != nil {
		return "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	// By id: GitHub doesn't accept a renamed repository's old name here.
	body := map[string]any{"repository_ids": []int64{r.ID}}
	if r.readOnly() {
		body["permissions"] = map[string]string{"contents": "read", "metadata": "read"}
	}
	path := fmt.Sprintf("/app/installations/%d/access_tokens", id)
	if err := c.call(ctx, jwt, "POST", path, body, &out); err != nil {
		return "", err
	}
	c.mu.Lock()
	if c.minted == nil {
		c.minted = map[string]minted{}
	}
	c.minted[key] = minted{token: out.Token, expires: out.ExpiresAt}
	c.mu.Unlock()
	return out.Token, nil
}

// installation finds repo, under its current name if it was renamed, and
// the app's installation on it that the connected person can access. The
// installation is 0 for a public repository the app can't push to for them.
// An *unreachable error means the person or the app can't see repo.
func (c *Client) installation(ctx context.Context, cn *conn, repo string) (int64, repoJSON, error) {
	tok, err := c.userToken(ctx, cn)
	if err != nil {
		return 0, repoJSON{}, err
	}
	// The person's token sees public repositories, and the private ones both
	// they and the app can access.
	r, err := c.lookup(ctx, tok, repo)
	if isNotFound(err) {
		return 0, r, &unreachable{fix: c.InstallURL(cn.app), msg: fmt.Sprintf("Beethoven can't reach %s as @%s. Check the name, "+
			"that @%s can see it on GitHub, and that the GitHub App has access to it", repo, cn.acct.Login, cn.acct.Login)}
	}
	if err != nil {
		return 0, r, err
	}
	jwt, err := cn.app.jwt()
	if err != nil {
		return 0, r, err
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	err = c.call(ctx, jwt, "GET", "/repos/"+r.FullName+"/installation", nil, &inst)
	if err != nil && !isNotFound(err) {
		return 0, r, err
	}
	if err == nil {
		insts, err := c.installations(ctx, cn)
		if err != nil {
			return 0, r, err
		}
		for _, in := range insts {
			if in.ID == inst.ID {
				return inst.ID, r, nil
			}
		}
	}
	if !r.Private {
		return 0, r, nil
	}
	return 0, r, &unreachable{fix: c.InstallURL(cn.app), msg: fmt.Sprintf("the GitHub App has no access to %s for @%s", repo, cn.acct.Login)}
}

// Installation is where the app is installed: an account or organization,
// on all of its repositories or selected ones.
type Installation struct {
	ID        int64  `json:"id"`
	Account   string `json:"account"`
	Type      string `json:"type"`      // User or Organization
	Selection string `json:"selection"` // all or selected
	URL       string `json:"url"`       // where it is managed
	Suspended bool   `json:"suspended,omitempty"`

	permissions map[string]string // what the account granted the app
}

// installations lists the app's installations the connected person can access.
func (c *Client) installations(ctx context.Context, cn *conn) ([]Installation, error) {
	tok, err := c.userToken(ctx, cn)
	if err != nil {
		return nil, err
	}
	var out struct {
		Installations []struct {
			ID      int64 `json:"id"`
			Account struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"account"`
			Selection   string            `json:"repository_selection"`
			HTMLURL     string            `json:"html_url"`
			SuspendedAt *time.Time        `json:"suspended_at"`
			Permissions map[string]string `json:"permissions"`
		} `json:"installations"`
	}
	list := []Installation{}
	for page := 1; page <= maxPages; page++ {
		out.Installations = nil
		if err := c.call(ctx, tok, "GET", fmt.Sprintf("/user/installations?per_page=100&page=%d", page), nil, &out); err != nil {
			return nil, err
		}
		for _, in := range out.Installations {
			list = append(list, Installation{ID: in.ID, Account: in.Account.Login, Type: in.Account.Type, Selection: in.Selection,
				URL: in.HTMLURL, Suspended: in.SuspendedAt != nil, permissions: in.Permissions})
		}
		if len(out.Installations) < 100 {
			break
		}
	}
	return list, nil
}
