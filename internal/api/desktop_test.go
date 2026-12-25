package api_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brdsmth/beethoven/internal/api"
	"github.com/brdsmth/beethoven/internal/automation"
	"github.com/brdsmth/beethoven/internal/fake"
	"github.com/brdsmth/beethoven/internal/store"
)

func TestDesktopSignIn(t *testing.T) {
	env := fake.NewEnv(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &api.Server{M: env.M, Auto: automation.New(env.M, log), GitHub: offlineGitHub(t), SignIn: true, Log: log}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	me, app := newBrowser(t, srv.URL), newBrowser(t, srv.URL)

	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	start := fmt.Sprintf(`{"challenge":%q}`, base64.RawURLEncoding.EncodeToString(sum[:]))
	code := func() string {
		t.Helper()
		status, out, _ := me.do("POST", "/api/auth/desktop", start)
		c, _ := out["code"].(string)
		if status != http.StatusCreated || c == "" {
			t.Fatalf("start: %d %v", status, out)
		}
		return c
	}
	finish := func(code, verifier string) int {
		t.Helper()
		status, _, _ := app.do("POST", "/api/auth/desktop/finish", fmt.Sprintf(`{"code":%q,"verifier":%q}`, code, verifier))
		return status
	}

	if status, _, _ := me.do("POST", "/api/auth/desktop", start); status != http.StatusUnauthorized {
		t.Errorf("start while signed out: %d, want 401", status)
	}
	_, out, _ := me.do("POST", "/api/auth/setup", `{"name":"Me","email":"me@example.com","password":"correct horse"}`)
	id := out["account"].(map[string]any)["id"].(string)
	if status, _, _ := me.do("POST", "/api/auth/desktop", `{"challenge":"short"}`); status != http.StatusBadRequest {
		t.Errorf("bad challenge: %d, want 400", status)
	}

	// Without the app's verifier a code is worth nothing, and trying uses it up.
	c := code()
	if got := finish(c, "someone else's"); got != http.StatusUnauthorized {
		t.Errorf("wrong verifier: %d, want 401", got)
	}
	if got := finish(c, verifier); got != http.StatusUnauthorized {
		t.Errorf("after a wrong verifier: %d, want 401", got)
	}
	if got := finish("", ""); got != http.StatusUnauthorized {
		t.Errorf("no code: %d, want 401", got)
	}

	c = code()
	if got := finish(c, verifier); got != http.StatusOK {
		t.Fatalf("finish: %d, want 200", got)
	}
	if status, _, _ := app.do("GET", "/api/sessions", ""); status != http.StatusOK {
		t.Errorf("signed-in app: %d, want 200", status)
	}
	if got := finish(c, verifier); got != http.StatusUnauthorized {
		t.Errorf("code used twice: %d, want 401", got)
	}

	// The app's login is its own: signing out of the browser leaves it.
	me.do("POST", "/api/auth/logout", "")
	if status, _, _ := app.do("GET", "/api/sessions", ""); status != http.StatusOK {
		t.Errorf("app after the browser signed out: %d, want 200", status)
	}

	// Someone deactivated between the two steps doesn't get in.
	token, err := env.M.Store().CreateInvite(t.Context(), &store.Invite{Role: store.RoleMember, CreatedBy: id})
	if err != nil {
		t.Fatal(err)
	}
	me = newBrowser(t, srv.URL)
	status, out, _ := me.do("POST", "/api/auth/invite",
		fmt.Sprintf(`{"token":%q,"name":"Guest","email":"guest@example.com","password":"correct horse"}`, token))
	guest, _ := out["account"].(map[string]any)
	if guest == nil {
		t.Fatalf("accept invite: %d %v", status, out)
	}
	c = code()
	if _, err := env.M.Store().UpdateAccount(t.Context(), guest["id"].(string), store.RoleMember, true); err != nil {
		t.Fatal(err)
	}
	if got := finish(c, verifier); got != http.StatusUnauthorized {
		t.Errorf("deactivated account: %d, want 401", got)
	}
}
