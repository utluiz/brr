package gui

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"brr/platform/clitool"
)

// toolStandIn is a command line tool that notes what it is asked, and
// changes nothing on this computer.
type toolStandIn struct {
	status clitool.Status
	fails  error
	asked  []string
}

func (s *toolStandIn) Status() clitool.Status { return s.status }

func (s *toolStandIn) Install(why string) error {
	s.asked = append(s.asked, "install: "+why)
	if s.fails == nil {
		s.status.State = clitool.Ready
	}
	return s.fails
}

func (s *toolStandIn) Remove(why string) error {
	s.asked = append(s.asked, "remove: "+why)
	if s.fails == nil {
		s.status.State = clitool.Absent
	}
	return s.fails
}

// Command Line Tool… says how the tool stands, and Install and Remove
// answer with how it stands after them.
func TestTheCommandLineToolIsInstalledOnRequest(t *testing.T) {
	app := New(t.TempDir())
	server := app.Handler(Frontend())

	// An app without its tool has nothing to offer.
	var none map[string]string
	for _, path := range []string{"/api/cli", "/api/cli/install", "/api/cli/remove"} {
		var body any
		if path != "/api/cli" {
			body = struct{}{}
		}
		if status := call(t, server, path, body, &none); status != http.StatusNotImplemented || none["error"] == "" {
			t.Errorf("%s without a tool: status %d, %v", path, status, none)
		}
	}

	tool := &toolStandIn{status: clitool.Status{
		State: clitool.Absent, How: clitool.Link, Tool: "/Applications/brr.app/Contents/Helpers/brr", Place: "/usr/local/bin/brr",
		Admin: true, Searched: true, ByHand: "sudo ln -sfn /Applications/brr.app/Contents/Helpers/brr /usr/local/bin/brr",
	}}
	app.CLI = tool
	var got cliReply
	if status := call(t, server, "/api/cli", nil, &got); status != http.StatusOK || got.Status != tool.status || got.Error != "" || len(tool.asked) != 0 {
		t.Errorf("asking: status %d, %+v; the tool was asked %v", status, got, tool.asked)
	}

	// Install: the system is told why, naming the folder of the link.
	if status := call(t, server, "/api/cli/install", struct{}{}, &got); status != http.StatusOK || got.State != clitool.Ready || got.Error != "" {
		t.Errorf("Install: status %d, %+v", status, got)
	}
	if status := call(t, server, "/api/cli/remove", struct{}{}, &got); status != http.StatusOK || got.State != clitool.Absent || got.Error != "" {
		t.Errorf("Remove: status %d, %+v", status, got)
	}
	folder := filepath.FromSlash("/usr/local/bin") // as this system writes a folder
	want := []string{
		"install: brr wants to put a link to its command line tool in " + folder + ".",
		"remove: brr wants to remove the link to its command line tool from " + folder + ".",
	}
	if strings.Join(tool.asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("the tool was asked\n%s\nwant\n%s", strings.Join(tool.asked, "\n"), strings.Join(want, "\n"))
	}

	// A question that the user turns down is no error: nothing changed, and the user knows why.
	tool.fails = clitool.ErrCancelled
	got = cliReply{}
	if status := call(t, server, "/api/cli/install", struct{}{}, &got); status != http.StatusOK || got.State != clitool.Absent || got.Error != "" {
		t.Errorf("a question turned down: status %d, %+v", status, got)
	}

	// What the system says when a step fails is shown, in a sentence, with how the tool stands.
	tool.fails = errors.New("ln: /usr/local/bin/brr: Read-only file system")
	for path, says := range map[string]string{
		"/api/cli/install": "The command line tool could not be installed: ln: /usr/local/bin/brr: Read-only file system",
		"/api/cli/remove":  "The command line tool could not be removed: ln: /usr/local/bin/brr: Read-only file system",
	} {
		got = cliReply{}
		if status := call(t, server, path, struct{}{}, &got); status != http.StatusInternalServerError || got.Error != says || got.State != clitool.Absent || got.Place != tool.status.Place {
			t.Errorf("%s that fails: status %d, %+v", path, status, got)
		}
	}
}
