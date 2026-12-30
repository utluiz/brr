package gui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// answers makes GitHub's answer for a session: a status and the address it
// sends on to, or a failure of the request itself.
func answers(status int, location string, err error) func(context.Context) (int, string, error) {
	return func(context.Context) (int, string, error) { return status, location, err }
}

// Check for Updates… says whether the latest release is later than this
// program, and why not when GitHub does not say.
func TestTheLatestReleaseIsComparedWithThisProgram(t *testing.T) {
	app := New(t.TempDir())
	app.OpenURL = func(string) error { return nil }
	server := app.Handler(Frontend())
	const release = "https://github.com/utluiz/brr/releases/tag/v1.4.0"

	for _, c := range []struct {
		what, version string
		status        int
		location      string
		err           error
		want          updateReply
		wantStatus    int
		wantError     string
	}{
		{what: "a later release", version: "1.3.9", status: 302, location: release,
			want: updateReply{Current: "1.3.9", Latest: "1.4.0", Newer: true, Opens: true}, wantStatus: 200},
		{what: "the release this program is", version: "1.4.0", status: 302, location: release,
			want: updateReply{Current: "1.4.0", Latest: "1.4.0", Opens: true}, wantStatus: 200},
		{what: "a program later than the release", version: "1.10.0", status: 302, location: release,
			want: updateReply{Current: "1.10.0", Latest: "1.4.0", Opens: true}, wantStatus: 200},
		{what: "a program run from the source", version: "dev", status: 302, location: release,
			want: updateReply{Current: "dev", Latest: "1.4.0", Newer: true, Opens: true}, wantStatus: 200},
		{what: "an address without its site", version: "1.3.9", status: 302, location: "/utluiz/brr/releases/tag/v1.4.0",
			want: updateReply{Current: "1.3.9", Latest: "1.4.0", Newer: true, Opens: true}, wantStatus: 200},
		{what: "a tag with a sign that an address writes another way", version: "1.4.0", status: 302, location: "https://github.com/utluiz/brr/releases/tag/v1.4.0%2Bmac",
			want: updateReply{Current: "1.4.0", Latest: "1.4.0+mac", Opens: true}, wantStatus: 200},
		{what: "a candidate of the next release", version: "1.4.0", status: 302, location: "https://github.com/utluiz/brr/releases/tag/v1.5.0-rc.1",
			want: updateReply{Current: "1.4.0", Latest: "1.5.0-rc.1", Newer: true, Opens: true}, wantStatus: 200},
		// With no release GitHub sends on to the list of releases, which answers 200.
		{what: "no release yet", version: "0.1.0", status: 200,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: 200},
		{what: "a repository the public does not see", version: "0.1.0", status: 404,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: 200},
		{what: "no connection", version: "0.1.0", err: errors.New("dial tcp: no such host"),
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be reached"},
		{what: "too many questions", version: "0.1.0", status: 429,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "an error (429)"},
		{what: "GitHub out of order", version: "0.1.0", status: 503,
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "an error (503)"},
		{what: "sent on to a page that is no release", version: "0.1.0", status: 302, location: "https://github.com/login",
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be read"},
		{what: "sent on to a release without a tag", version: "0.1.0", status: 302, location: "https://github.com/utluiz/brr/releases/tag/",
			want: updateReply{Current: "0.1.0", Opens: true}, wantStatus: http.StatusBadGateway, wantError: "could not be read"},
	} {
		app.About = About{Version: c.version}
		app.Releases = answers(c.status, c.location, c.err)
		var got updateReply
		status := call(t, server, "/api/update", nil, &got)
		said := got.Error
		got.Error = ""
		if status != c.wantStatus || got != c.want || (c.wantError == "") != (said == "") || !strings.Contains(said, c.wantError) {
			t.Errorf("%s: status %d, %+v, it says %q; want status %d, %+v, saying %q", c.what, status, got, said, c.wantStatus, c.want, c.wantError)
		}
		// What the system said is not shown: it is no sentence for the user.
		if strings.Contains(said, "dial tcp") {
			t.Errorf("%s: it says %q", c.what, said)
		}
	}

	// Without a browser the page offers no button.
	app.OpenURL = nil
	app.About, app.Releases = About{Version: "1.0.0"}, answers(302, release, nil)
	var got updateReply
	if call(t, server, "/api/update", nil, &got); got.Opens || !got.Newer {
		t.Errorf("without a browser: %+v", got)
	}
}

// site stands in for GitHub's web site: where each address sends on to,
// and which addresses were asked for.
type site struct {
	onward map[string]string // by path; a path that is not here answers 200
	asked  []string
}

func (s *site) RoundTrip(request *http.Request) (*http.Response, error) {
	s.asked = append(s.asked, request.URL.Path)
	response := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: request}
	if next, ok := s.onward[request.URL.Path]; ok {
		response.StatusCode = http.StatusFound
		response.Header.Set("Location", next)
	}
	if request.Header.Get("User-Agent") != "brr" || request.Header.Get("Authorization") != "" || request.URL.RawQuery != "" {
		response.StatusCode = http.StatusBadRequest // the request names the repository and the program, nothing else
	}
	return response, nil
}

// The page of the latest release is asked for as a browser would, up to
// the address of the release: that page itself is not fetched.
func TestTheRequestStopsAtTheAddressOfTheRelease(t *testing.T) {
	for _, c := range []struct {
		what       string
		onward     map[string]string
		wantStatus int
		wantTag    string
		wantAsked  string
	}{
		{what: "a release", onward: map[string]string{"/utluiz/brr/releases/latest": "https://github.com/utluiz/brr/releases/tag/v1.4.0"},
			wantStatus: 302, wantTag: "v1.4.0", wantAsked: "/utluiz/brr/releases/latest"},
		{what: "no release: on to the list", onward: map[string]string{"/utluiz/brr/releases/latest": "https://github.com/utluiz/brr/releases"},
			wantStatus: 200, wantAsked: "/utluiz/brr/releases/latest /utluiz/brr/releases"},
		{what: "a repository with another name by now", onward: map[string]string{
			"/utluiz/brr/releases/latest": "https://github.com/other/name/releases/latest",
			"/other/name/releases/latest": "/other/name/releases/tag/v2.0.0"},
			wantStatus: 302, wantTag: "v2.0.0", wantAsked: "/utluiz/brr/releases/latest /other/name/releases/latest"},
		{what: "sent round in a circle", onward: map[string]string{"/utluiz/brr/releases/latest": "/utluiz/brr/releases/latest"},
			wantStatus: 302, wantAsked: strings.TrimSpace(strings.Repeat("/utluiz/brr/releases/latest ", 5))},
	} {
		github := &site{onward: c.onward}
		status, location, err := askPage(context.Background(), &http.Client{Transport: github, CheckRedirect: stopAtRelease}, releasePage)
		tag, _ := releaseTag(location)
		if asked := strings.Join(github.asked, " "); err != nil || status != c.wantStatus || tag != c.wantTag || asked != c.wantAsked {
			t.Errorf("%s: status %d, sent on to %q (tag %q), error %v, after asking for %s; want status %d, tag %q, after asking for %s",
				c.what, status, location, tag, err, asked, c.wantStatus, c.wantTag, c.wantAsked)
		}
	}
	if releasePage != "https://github.com/utluiz/brr/releases/latest" {
		t.Errorf("the page asked for is %s", releasePage)
	}
}

// GitHub itself, asked as the app asks it. It runs only when it is asked
// to, and makes one request that names the repository:
//
//	BRR_UPDATE_LIVE=1 go test ./gui -run LiveRelease -v
func TestLiveRelease(t *testing.T) {
	if os.Getenv("BRR_UPDATE_LIVE") == "" {
		t.Skip("set BRR_UPDATE_LIVE to ask GitHub for real")
	}
	app := New(t.TempDir())
	app.About = About{Version: "0.0.1"}
	reply, status := app.checkUpdate(context.Background())
	if status != 0 || reply.Error != "" {
		t.Fatalf("GitHub did not say: status %d, %+v", status, reply)
	}
	if reply.Latest == "" {
		t.Log("GitHub knows the repository has no release, or the public does not see it")
		return
	}
	if _, ok := readVersion(reply.Latest); !ok || !reply.Newer {
		t.Errorf("the latest release is %q, which is no version later than 0.0.1", reply.Latest)
	}
	t.Logf("the latest release is %s", reply.Latest)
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

	app.OpenURL = func(string) error { return errors.New("no browser is set up") }
	if status := call(t, server, "/api/update/open", struct{}{}, &got); status != http.StatusInternalServerError || !strings.Contains(got["error"], "no browser is set up") {
		t.Errorf("a browser that does not open: status %d, %v", status, got)
	}
	app.OpenURL = nil
	if status := call(t, server, "/api/update/open", struct{}{}, &got); status != http.StatusNotImplemented || got["error"] == "" {
		t.Errorf("without a browser: status %d, %v", status, got)
	}
}
