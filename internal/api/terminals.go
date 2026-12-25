package api

import (
	"net/http"
	"time"

	"github.com/brdsmth/beethoven/internal/access"
	"github.com/brdsmth/beethoven/internal/session"
	"github.com/brdsmth/beethoven/internal/store"
	"github.com/brdsmth/beethoven/internal/terminal"
)

// Terminals: whoever may read a session watches them, on its event stream.
// Whoever may prompt it, and so already decides what runs in its sandbox,
// may open them and type.

// openTerminal opens a new terminal, starting the sandbox if needed.
func (s *Server) openTerminal(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.session(w, r, access.PromptSession, "open a terminal here")
	if !ok {
		return
	}
	st, err := s.M.OpenTerminal(r.Context(), sess.ID, s.author(r))
	if err != nil {
		replyErr(w, err)
		return
	}
	reply(w, http.StatusCreated, st)
}

func (s *Server) typeInTerminal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Data string `json:"data"`
	}
	sess, ok := s.session(w, r, access.PromptSession, "type in this terminal")
	if !ok || !decode(w, r, &in) {
		return
	}
	done(w, s.M.TypeInTerminal(r.Context(), sess.ID, r.PathValue("tid"), in.Data))
}

func (s *Server) resizeTerminal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	sess, ok := s.session(w, r, access.PromptSession, "resize this terminal")
	if !ok || !decode(w, r, &in) {
		return
	}
	done(w, s.M.ResizeTerminal(r.Context(), sess.ID, r.PathValue("tid"), in.Cols, in.Rows))
}

func (s *Server) closeTerminal(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.session(w, r, access.PromptSession, "close this terminal")
	if !ok {
		return
	}
	done(w, s.M.CloseTerminal(r.Context(), sess.ID, r.PathValue("tid")))
}

func done(w http.ResponseWriter, err error) {
	if err != nil {
		replyErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendTerminals brings a new viewer up to date: the terminals there are and
// what each has printed. Live output may overlap it; offsets tell.
func (s *Server) sendTerminals(r *http.Request, stream *sseStream, sessionID string) {
	list, err := s.M.Terminals(r.Context(), sessionID)
	if err != nil {
		return
	}
	states := []terminal.State{}
	for _, t := range list {
		states = append(states, t.State())
	}
	send := func(typ string, data any) {
		stream.send(store.Event{Session: sessionID, Type: typ, Data: mustJSON(data), At: time.Now()})
	}
	send(session.EvTerminals, states)
	for i, t := range list {
		from, data := t.Snapshot()
		send(session.EvTerminalOutput, session.TerminalOutput{ID: states[i].ID, From: from, Data: data})
	}
}
