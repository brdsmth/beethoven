package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Signing in to the desktop app happens in the person's own browser, where
// their password manager and existing login are. The app keeps a random
// verifier and opens the browser with its SHA-256, the challenge. Once the
// person agrees, the browser hands the app a single-use code through a
// beethoven:// link, and the app redeems it with the verifier for a login of
// its own. A code seen by anything else is useless without the verifier.

const handoffFor = 2 * time.Minute

var challengeFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`) // SHA-256, base64url

type handoff struct {
	account   string
	challenge string
	expires   time.Time
}

// handoffs are the logins on their way to a desktop app, by code.
type handoffs struct {
	mu sync.Mutex
	m  map[string]handoff
}

func (h *handoffs) start(accountID, challenge string) string {
	b := make([]byte, 32)
	rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]handoff{}
	}
	for k, v := range h.m {
		if time.Now().After(v.expires) {
			delete(h.m, k)
		}
	}
	h.m[code] = handoff{account: accountID, challenge: challenge, expires: time.Now().Add(handoffFor)}
	return code
}

// take uses a code up, whether or not the verifier fits.
func (h *handoffs) take(code, verifier string) (accountID string, ok bool) {
	h.mu.Lock()
	v, found := h.m[code]
	delete(h.m, code)
	h.mu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	fits := subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(v.challenge)) == 1
	return v.account, found && fits && time.Now().Before(v.expires)
}

// startDesktop makes a code that signs a desktop app in as the person whose
// browser asks. Only a browser's login will do: an API token can't be traded
// for one.
func (s *Server) startDesktop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
	}
	if !decode(w, r, &in) {
		return
	}
	a, err := s.account(r)
	if err != nil {
		fail(w, http.StatusUnauthorized, "sign in required")
		return
	}
	if !challengeFormat.MatchString(in.Challenge) {
		fail(w, http.StatusBadRequest, "this sign-in link is incomplete: start again from the desktop app")
		return
	}
	reply(w, http.StatusCreated, map[string]string{"code": s.handoffs.start(a.ID, in.Challenge)})
}

// finishDesktop signs the desktop app in with a code and its verifier.
func (s *Server) finishDesktop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}
	if !decode(w, r, &in) {
		return
	}
	id, ok := s.handoffs.take(in.Code, in.Verifier)
	if !ok {
		fail(w, http.StatusUnauthorized, "this sign-in has expired: start again from the desktop app")
		return
	}
	a, err := s.M.Store().Account(r.Context(), id)
	if err != nil {
		replyErr(w, err)
		return
	}
	if a.Disabled {
		fail(w, http.StatusUnauthorized, "this account is deactivated")
		return
	}
	s.signInAs(w, r, a, http.StatusOK)
}
