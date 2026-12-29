package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The About screen gets its words from the session and its logo from the pages.
func TestAbout(t *testing.T) {
	app := New(t.TempDir())
	app.About = About{Version: "1.2.3", Built: "2026-12-28T14:03:07Z"}
	server := app.Handler(Frontend())

	var got aboutReply
	if status := call(t, server, "/api/about", nil, &got); status != http.StatusOK {
		t.Fatalf("/api/about: status %d", status)
	}
	want := aboutReply{Name: "brr", Tagline: "Bulk renaming goes brr", StandsFor: "Bulk Rename Repeat", Version: "1.2.3", Built: "2026-12-28T14:03:07Z"}
	if got != want {
		t.Errorf("/api/about: %+v, want %+v", got, want)
	}

	logo := httptest.NewRecorder()
	server.ServeHTTP(logo, httptest.NewRequest("GET", "/logo.svg", nil))
	if kind := logo.Header().Get("Content-Type"); logo.Code != http.StatusOK || !strings.HasPrefix(kind, "image/svg+xml") || !strings.Contains(logo.Body.String(), "<svg") {
		t.Errorf("/logo.svg: status %d, type %q, %d bytes (run `mise run icons`)", logo.Code, kind, logo.Body.Len())
	}

	start := httptest.NewRecorder()
	server.ServeHTTP(start, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(start.Body.String(), "<title>"+Tagline+"</title>") {
		t.Errorf("the start page is not titled %q: %s", Tagline, start.Body)
	}
}
