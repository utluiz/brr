package gui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The stylesheet a page gets: as the file is for the system's theme, and
// with the question of light or dark answered for a theme that is kept.
func TestThemeIsServedAndKept(t *testing.T) {
	app, server, _, stateDir := session(t, "a.txt")
	file, err := fs.ReadFile(Frontend(), "theme.css")
	if err != nil {
		t.Fatal(err)
	}
	sheet := func() string {
		t.Helper()
		reply := httptest.NewRecorder()
		server.ServeHTTP(reply, httptest.NewRequest(http.MethodGet, "/theme.css", nil))
		response := reply.Result()
		body, _ := io.ReadAll(response.Body)
		if kind, cache := response.Header.Get("Content-Type"), response.Header.Get("Cache-Control"); response.StatusCode != http.StatusOK || !strings.HasPrefix(kind, "text/css") || cache != "no-store" {
			t.Errorf("theme.css is served as %q, cached %q", kind, cache)
		}
		return string(body)
	}

	if got := sheet(); got != string(file) {
		t.Error("with the system's theme the stylesheet is not the file as it is")
	}
	if !strings.Contains(string(file), "@media (prefers-color-scheme: dark)") || !strings.Contains(string(file), "color-scheme: light dark;") {
		t.Fatal("theme.css no longer asks the system for dark the way themed expects")
	}

	for _, c := range []struct{ theme, always, never string }{
		{ThemeDark, "@media (min-width: 0)", "(min-width: 9999999px)"},
		{ThemeLight, "@media (min-width: 9999999px)", "(min-width: 0)"},
	} {
		if !app.SetTheme(c.theme) {
			t.Fatalf("SetTheme(%q) is refused", c.theme)
		}
		got := sheet()
		if strings.Contains(got, "prefers-color-scheme") || !strings.Contains(got, c.always) || strings.Contains(got, c.never) ||
			!strings.Contains(got, "color-scheme: "+c.theme+";") {
			t.Errorf("%s: the stylesheet still asks the system, or answers wrongly", c.theme)
		}
		if len(got) == len(file) && got == string(file) {
			t.Errorf("%s: the stylesheet did not change", c.theme)
		}
		if next := New(stateDir).Theme(); next != c.theme {
			t.Errorf("%s: the next run has %q", c.theme, next)
		}
	}

	if app.SetTheme("sepia") || app.Theme() != ThemeLight {
		t.Errorf("a theme that does not exist is taken, or changes the one kept: %q", app.Theme())
	}
	if !app.SetTheme(ThemeSystem) || sheet() != string(file) || New(stateDir).Theme() != ThemeSystem {
		t.Error("back to the system's theme: the stylesheet or the settings do not follow")
	}
}
