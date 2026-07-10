package apiserver

import (
	"net/http"
)

// registerUIRoutes serves the web UI's static files (see ui/ at the repo
// root) at GET /ui/, mirroring how kubectl's dashboard or any SPA is served
// alongside its API — same origin, so the browser never needs CORS for the
// UI's own requests. "/ui" (no trailing slash) 302s to "/ui/" automatically,
// a built-in net/http.ServeMux behavior for subtree patterns. "/" redirects
// there too, so opening the bare server address lands on the UI.
func registerUIRoutes(mux *http.ServeMux, uiDir string) {
	// no-cache (not no-store): http.FileServer still honors the browser's
	// conditional GET (If-Modified-Since against Last-Modified) and returns
	// 304s, so this doesn't defeat caching -- it just forces a revalidation
	// round trip instead of serving straight from the HTTP cache with no
	// request at all. Matters specifically because there's no build step
	// here (see ui/index.html's loadUI(), which fetches+evals each .js/.jsx
	// file once per page load): without this, a fix to one of those files
	// can silently keep serving the old cached copy to an already-open tab
	// or an ordinary (non-hard) reload.
	fileServer := noCache(http.FileServer(http.Dir(uiDir)))
	mux.Handle("GET /ui/", http.StripPrefix("/ui/", fileServer))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/", http.StatusFound)
	})
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// withCORS lets the UI be served from a different origin than the API
// during development (e.g. a separate static file server or dev proxy)
// without the browser blocking requests — the API itself still requires a
// valid bearer token on every route that needs one, so this only relaxes
// which origins may *attempt* a request, not who's authorized to succeed.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
