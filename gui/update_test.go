package gui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// answers makes GitHub's answer for a session: a status and a body, or a
// failure of the request itself.
func answers(status int, body string, err error) func(context.Context) (int, []byte, error) {
	return func(context.Context) (int, []byte, error) { return status, []byte(body), err }
}

// Check for Updates… says whether the latest release is later than this
// program, and why not when GitHub does not say.
func TestTheLatestReleaseIsComparedWithThisProgram(t *testing.T) {
	app := New(t.TempDir())
	app.OpenURL = func(string) error { return nil }
	server := app.Handler(Frontend())
	const release = `{"tag_name":"v1.4.0","html_url":"https://example.com/elsewhere","name":"brr 1.4.0","draft":false}`

	for _, c := range []struct {
		what, version string
		status        int
		body          string
		err           error
		want          updateReply
		wantStatus    int
		wantError     string
	}{
		{what: "a later release", version: "1.3.9", status: 200, body: release,
			want: updateReply{Current: "1.3.9", Latest: "1.4.0", Newer: true, Opens: true}, wantStatus: 200},
		{what: "the release this program is", version: "1.4.0", status: 200, body: release,
			want: updateReply{Current: "1.4.0", Latest: "1.4.0", Opens: true}, wantStatus: 200},
		{what: "a program later than the release", version: "1.10.0", status: 200, body: release,
			want: updateReply{Current: "1.10.0", Latest: "1.4.0", Opens: true}, wantStatus: 200},
		{what: "a program run from the source", version: "dev", status: 200, body: release,
			want: updateReply{Current: "dev", Latest: "1.4.0", Newer: true, Opens: true}, wantStatus: 200},
		{what: "no release yet", version: "0.1.0", status: 404, body: `{"message":"Not Found"}`,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: 200},
		{what: "no connection", version: "0.1.0", err: errors.New("dial tcp: no such host"),
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be reached"},
		{what: "too many questions", version: "0.1.0", status: 403, body: `{"message":"API rate limit exceeded"}`,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "an error (403)"},
		{what: "an answer that names no release", version: "0.1.0", status: 200, body: `{"tag_name":" "}`,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be read"},
		{what: "an answer that is no JSON", version: "0.1.0", status: 200, body: `<html>`,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be read"},
	} {
		app.About = About{Version: c.version}
		app.Releases = answers(c.status, c.body, c.err)
		var got updateReply
		status := call(t, server, "/api/update", nil, &got)
		said := got.Error
		got.Error = ""
		if status != c.wantStatus || got != c.want || (c.wantError == "") != (said == "") || !strings.Contains(said, c.wantError) {
			t.Errorf("%s: status %d, %+v, it says %q; want status %d, %+v, saying %q", c.what, status, got, said, c.wantStatus, c.want, c.wantError)
		}
		// What GitHub or the system said is not shown: it is no sentence for the user.
		if strings.Contains(said, "dial tcp") || strings.Contains(said, "rate limit") {
			t.Errorf("%s: it says %q", c.what, said)
		}
	}

	// Without a browser the page offers no button.
	app.OpenURL = nil
	app.About, app.Releases = About{Version: "1.0.0"}, answers(200, release, nil)
	var got updateReply
	if call(t, server, "/api/update", nil, &got); got.Opens || !got.Newer {
		t.Errorf("without a browser: %+v", got)
	}
}

func TestWhichVersionIsLater(t *testing.T) {
	for _, c := range []struct {
		release, program string
		want             bool
	}{
		{"0.2.0", "0.1.0", true},
		{"0.1.1", "0.1.0", true},
		{"1.0.0", "0.9.9", true},
		{"0.10.0", "0.9.0", true}, // numbers, not letters
		{"1.0.1", "1.0", true},
		{"0.1.0", "0.1.0", false},
		{"1.0", "1.0.0", false},
		{"0.1.0", "0.2.0", false},
		{"0.9.0", "0.10.0", false},
		{"0.1.0", "dev", true},
		{"0.1.0", "", true},
		// A candidate comes before its release, and after the release before it.
		{"1.2.0", "1.2.0-rc.1", true},
		{"1.1.9", "1.2.0-rc.1", false},
		{"1.2.0-rc.1", "1.2.0", false},
		{"1.2.0-rc.1", "1.1.9", true},
		{"1.2.0-rc.2", "1.2.0-rc.1", true},
		{"1.2.0-rc.10", "1.2.0-rc.9", true},
		{"1.2.0-rc.1", "1.2.0-rc.1", false},
		{"1.2.0-rc.1", "1.2.0-beta.3", true},
		{"1.2.0-rc.1", "1.2.0-rc", true},
		{"1.2.0-rc", "1.2.0-1", true}, // a number before a word
		{"1.2.0+mac", "1.2.0", false}, // how it was built is not which it is
		// A tag that is no version cannot be compared: it is another one, or the same.
		{"nightly", "0.1.0", true},
		{"nightly", "nightly", false},
		{"1.0.x", "1.0.0", true},
		{"1.0.0-", "1.0.0", true},
	} {
		if got := newerThan(c.release, c.program); got != c.want {
			t.Errorf("newerThan(%q, %q) = %v, want %v", c.release, c.program, got, c.want)
		}
	}
}

// The button of the dialog opens the page of the latest release, whatever
// the page asks for: the address is the app's own.
func TestTheReleasePageOpensInTheBrowser(t *testing.T) {
	app := New(t.TempDir())
	server := app.Handler(Frontend())
	var opened []string
	app.OpenURL = func(address string) error { opened = append(opened, address); return nil }

	var got map[string]string
	if status := call(t, server, "/api/update/open", map[string]string{"address": "https://example.com/"}, &got); status != http.StatusOK {
		t.Fatalf("/api/update/open: status %d, %v", status, got)
	}
	const want = "https://github.com/utluiz/brr/releases/latest"
	if len(opened) != 1 || opened[0] != want || got["opened"] != want {
		t.Errorf("the browser was asked for %q, and the page told %q; want %q", opened, got["opened"], want)
	}
	if !strings.HasPrefix(latestRelease, "https://api.github.com/repos/utluiz/brr/") {
		t.Errorf("the latest release is asked of %s", latestRelease)
	}

	app.OpenURL = func(string) error { return errors.New("no browser is set up") }
	if status := call(t, server, "/api/update/open", struct{}{}, &got); status != http.StatusInternalServerError || !strings.Contains(got["error"], "no browser is set up") {
		t.Errorf("a browser that does not open: status %d, %v", status, got)
	}
	app.OpenURL = nil
	if status := call(t, server, "/api/update/open", struct{}{}, &got); status != http.StatusNotImplemented || got["error"] == "" {
		t.Errorf("without a browser: status %d, %v", status, got)
	}
}
