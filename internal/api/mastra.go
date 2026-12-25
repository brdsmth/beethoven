package api

import (
	"net/http"
	"net/http/httputil"
)

// mastraPath is where Mastra Studio is served, here and on Mastra itself.
const mastraPath = "/mastra"

// mayTrace reports whether a request may open Mastra Studio. Its traces hold
// every session, those people keep private included, so only the server's
// owner may.
func (s *Server) mayTrace(r *http.Request) bool {
	return s.Mastra != nil && actor(r).Owner()
}

// mastra passes requests on to Mastra, which has no sign-in and so no
// address of its own. It gets Mastra's token and nothing of Beethoven's.
func (s *Server) mastra(w http.ResponseWriter, r *http.Request) {
	if s.Mastra == nil {
		hidden(w)
		return
	}
	if !s.mayTrace(r) {
		forbid(w, "open traces: only this server's owner can")
		return
	}
	(&httputil.ReverseProxy{
		FlushInterval: -1, // it streams
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(s.Mastra)
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del("Authorization")
			if s.MastraToken != "" {
				p.Out.Header.Set("Authorization", "Bearer "+s.MastraToken)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.Log.Warn("reach Mastra", "err", err)
			fail(w, http.StatusBadGateway, "Mastra can't be reached; it may be restarting")
		},
	}).ServeHTTP(w, r)
}
