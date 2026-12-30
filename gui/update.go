package gui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"brr/core"
)

// Check for Updates… of the menu asks GitHub for the latest release of the
// app and says whether it is later than this program. The app asks only
// then, never by itself, and the request says nothing of the user or of
// this program: it names the repository alone.

// repository is where the app is released: owner/name on GitHub.
const repository = "utluiz/brr"

const (
	// latestRelease answers with the release made last that is neither a
	// draft nor a pre-release, or with 404 when there is none.
	latestRelease = "https://api.github.com/repos/" + repository + "/releases/latest"
	// releasePage is the page of that release, with its downloads: GitHub
	// sends the browser on from this address to the release itself.
	releasePage = "https://github.com/" + repository + "/releases/latest"
)

// updateTimeout bounds the question to GitHub.
const updateTimeout = 15 * time.Second

// updateReply is the answer to /api/update.
type updateReply struct {
	Current string `json:"current"`          // the version of this program
	Latest  string `json:"latest,omitempty"` // the version of the latest release; empty when there is none, or when it is not known
	Newer   bool   `json:"newer"`            // the latest release is later than this program
	Opens   bool   `json:"opens"`            // the page of the release can be opened in the browser
	Error   string `json:"error,omitempty"`  // why GitHub did not say, in the language the session speaks
}

// checkUpdate asks for the latest release and compares it with this
// program. No release at all is an answer too: none is later.
func (a *App) checkUpdate(ctx context.Context) (updateReply, int) {
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	ask := a.Releases
	if ask == nil {
		ask = askGitHub
	}
	out := updateReply{Current: a.About.Version, Opens: a.OpenURL != nil}
	status, body, err := ask(ctx)
	var release struct {
		Tag string `json:"tag_name"`
	}
	switch {
	case err != nil:
		out.Error = say("session.update.unreachable", "GitHub could not be reached. Check the connection to the internet and try again.", "Reason shown in the update dialog when the request to GitHub, the web site that holds the app's releases, did not get through.")
	case status == http.StatusNotFound:
		return out, 0
	case status != http.StatusOK:
		out.Error = say("session.update.refused", "GitHub answered with an error ({status}). Try again later.", "Reason shown in the update dialog when GitHub, the web site that holds the app's releases, refuses the request; {status} is the number of the HTTP error, such as 403.", "status", status)
	case json.Unmarshal(body, &release) != nil || strings.TrimSpace(release.Tag) == "":
		out.Error = say("session.update.unreadable", "GitHub's answer could not be read. Try again later.", "Reason shown in the update dialog when GitHub, the web site that holds the app's releases, answers with something that names no release.")
	}
	if out.Error != "" {
		return out, http.StatusBadGateway
	}
	// A release is tagged with its version after a v: v1.4.0.
	out.Latest = strings.TrimPrefix(strings.TrimSpace(release.Tag), "v")
	out.Newer = newerThan(out.Latest, out.Current)
	return out, 0
}

// askGitHub asks GitHub for the latest release.
func askGitHub(ctx context.Context) (status int, body []byte, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, latestRelease, nil)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", core.ProgramName) // GitHub answers no request without one
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	return response.StatusCode, body, err
}

// newerThan reports whether a release is later than this program. A
// program without a version that can be read, as one run from the source
// is, is older than any release.
func newerThan(release, program string) bool {
	theirs, ok := readVersion(release)
	if !ok {
		return release != program // not to be compared: another one, at least
	}
	ours, ok := readVersion(program)
	if !ok {
		return true
	}
	return theirs.after(ours)
}

// version is a version as the VERSION file writes it: numbers joined by
// dots, and for a candidate of a release a hyphen and its name, as in
// 1.4.0-rc.1.
type version struct {
	numbers   []int    // 1.4.0: 1, 4 and 0
	candidate []string // rc.1: rc and 1; a release has none
}

func readVersion(text string) (version, bool) {
	text, _, _ = strings.Cut(text, "+") // what follows a plus sign says how it was built, not which it is
	numbers, name, candidate := strings.Cut(text, "-")
	var v version
	for _, part := range strings.Split(numbers, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return version{}, false
		}
		v.numbers = append(v.numbers, n)
	}
	if candidate {
		if name == "" {
			return version{}, false
		}
		v.candidate = strings.Split(name, ".")
	}
	return v, true
}

// after reports whether v comes after w, in the order of Semantic
// Versioning: by the numbers, where one with fewer has zeros for the rest;
// then a candidate before its release, and candidates by their names, part
// by part, a number before a word.
func (v version) after(w version) bool {
	for i := range max(len(v.numbers), len(w.numbers)) {
		var a, b int
		if i < len(v.numbers) {
			a = v.numbers[i]
		}
		if i < len(w.numbers) {
			b = w.numbers[i]
		}
		if a != b {
			return a > b
		}
	}
	if len(v.candidate) == 0 || len(w.candidate) == 0 {
		return len(v.candidate) == 0 && len(w.candidate) > 0
	}
	for i := range min(len(v.candidate), len(w.candidate)) {
		a, b := v.candidate[i], w.candidate[i]
		if a == b {
			continue
		}
		x, wordA := strconv.Atoi(a)
		y, wordB := strconv.Atoi(b)
		switch {
		case wordA == nil && wordB == nil:
			return x > y
		case wordA == nil || wordB == nil:
			return wordA != nil
		}
		return a > b
	}
	return len(v.candidate) > len(w.candidate)
}

func (a *App) updateRoutes(mux *http.ServeMux) {
	// GitHub takes a moment to answer: not under the session's lock.
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		value, status := a.checkUpdate(r.Context())
		reply(w, value, status)
	})
	// The page of the latest release. The address is the app's own: a page
	// cannot have the app open another.
	mux.HandleFunc("POST /api/update/open", func(w http.ResponseWriter, r *http.Request) {
		if a.OpenURL == nil {
			reply(w, fail("There is no browser to open the page in"), http.StatusNotImplemented)
			return
		}
		if err := a.OpenURL(releasePage); err != nil {
			reply(w, fail(say("session.update.page.failed", "The release page could not be opened: {reason}", "Shown in the update dialog when the web page of the latest release cannot be opened in the browser; {reason} is what the system said.", "reason", err)), http.StatusInternalServerError)
			return
		}
		reply(w, map[string]string{"opened": releasePage}, 0)
	})
}
