package gui

import (
	"crypto/rand"
	"crypto/subtle"
	"net/http"
)

// The pages in a browser, for development: brr-gui --serve. The window
// needs none of this: nothing else can reach the handler it shows.
//
// A browser sends a request to a local address for any page that asks,
// whatever site the page came from, and the API renames files. So a run
// has a token. The address that the program prints carries it; the browser
// that opens that address gets a cookie, and only requests with the cookie
// are answered. A page of another site has neither: it cannot read the
// token, and the browser does not send the cookie along with its requests.
//
// The bare address works too when a person opens it: see typed.

// tokenCookie names the cookie that holds the token of the run.
const tokenCookie = "brr_token"

// NewToken returns the token of one run: random, and too long to guess.
func NewToken() string { return rand.Text() }

// WithToken answers only a browser that was given the token of the run.
//
// A request that names the token in its address, as ?token=, gets the
// cookie and is sent on to "/": by a page that moves on by itself, so that
// the request for "/" comes from this address and the browser sends the
// cookie with it. Every other request needs the cookie, or is refused.
func WithToken(token string, next http.Handler) http.Handler {
	right := func(given string) bool {
		return token != "" && subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if right(r.URL.Query().Get("token")) || typed(r) {
			// HttpOnly: no script reads it. SameSite=Strict: it goes with no
			// request that another site makes, not even a link to here. Not
			// Secure: the pages are served over plain HTTP, to this computer.
			http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode}) //nolint:gosec // no Secure, as said above
			moveOn(w, "/")
			return
		}
		if cookie, err := r.Cookie(tokenCookie); err != nil || !right(cookie.Value) {
			http.Error(w, "Open the address that brr-gui printed when it started: it holds the token of this run", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// typed reports whether the browser says that a person opened this address
// (typed it, a bookmark, another program) and no page asked for it. A page
// of another site cannot make its request say so, and the tasks of the
// dev loop open the bare address: it gets the cookie as the token would.
// A browser that does not say where a request comes from needs the token.
func typed(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/" &&
		r.Header.Get("Sec-Fetch-Site") == "none" && r.Header.Get("Sec-Fetch-Mode") == "navigate"
}
