package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/brdsmth/beethoven/internal/api"
	"github.com/brdsmth/beethoven/internal/automation"
	"github.com/brdsmth/beethoven/internal/fake"
)

func TestOnlyTheOwnerOpensMastra(t *testing.T) {
	var got *http.Request
	studio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		http.SetCookie(w, &http.Cookie{Name: "theirs", Value: "x"})
		io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
	}))
	defer studio.Close()
	at, _ := url.Parse(studio.URL)
	env := fake.NewEnv(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &api.Server{M: env.M, Auto: automation.New(env.M, log), GitHub: offlineGitHub(t), SignIn: true, Log: log, Mastra: at, MastraToken: "sesame"}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	owner, admin := newBrowser(t, srv.URL), newBrowser(t, srv.URL)
	if code, _, _ := owner.do("GET", "/mastra/api/agents", ""); code != http.StatusUnauthorized || got != nil {
		t.Fatalf("signed out: %d", code)
	}
	owner.do("POST", "/api/auth/setup", `{"name":"Me","email":"me@example.com","password":"correct horse"}`)
	code, out, res := owner.do("GET", "/mastra/api/agents?x=1", "")
	if code != http.StatusOK || out["path"] != "/mastra/api/agents" || got.URL.RawQuery != "x=1" {
		t.Fatalf("owner: %d %v", code, out)
	}
	if got.Header.Get("Authorization") != "Bearer sesame" || got.Header.Get("Cookie") != "" || res.Header.Get("Set-Cookie") != "" {
		t.Errorf("sent %v, got back %v", got.Header, res.Header)
	}
	if _, info, _ := owner.do("GET", "/api/info", ""); info["traces"] != true {
		t.Errorf("owner's info: %v", info)
	}

	_, inv, _ := owner.do("POST", "/api/invites", `{"role":"admin"}`)
	token, _ := inv["token"].(string)
	if code, out, _ := admin.do("POST", "/api/auth/invite", `{"token":"`+token+`","name":"A","email":"a@example.com","password":"correct horse"}`); code >= 300 {
		t.Fatalf("invite: %v; accept: %d %v", inv, code, out)
	}
	if code, _, _ := admin.do("GET", "/mastra/api/agents", ""); code != http.StatusForbidden {
		t.Errorf("an admin: %d, want 403", code)
	}
	if _, info, _ := admin.do("GET", "/api/info", ""); info["traces"] != false {
		t.Errorf("an admin's info: %v", info)
	}
	studio.Close()
	if code, _, _ := owner.do("GET", "/mastra/api/agents", ""); code != http.StatusBadGateway {
		t.Errorf("Mastra gone: %d, want 502", code)
	}
}
