package web

import "net/http"

// handleBangs lists the external bang definitions this build knows about, so a
// client can discover them instead of guessing names.
func (srv *Server) handleBangs(w http.ResponseWriter, r *http.Request) {
	names := srv.bangsTable.Names()
	out := make(map[string]string, len(names))
	for _, name := range names {
		if template, ok := srv.bangsTable.Lookup(name); ok {
			out[name] = template
		}
	}
	srv.writeJSON(w, out)
}
