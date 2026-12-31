package gui

import (
	"errors"
	"net/http"
	"path/filepath"

	"brr/platform/clitool"
)

// Command Line Tool… of the menu makes the tool that came with the app
// answer to its name in a terminal: a link to it on a Mac and on Linux,
// its folder in the Path variable on Windows. The dialog says how the
// tool stands and what Install would do, with the command that does the
// same by hand. Nothing happens before the user chooses Install, and
// Remove takes it back. See platform/clitool.

// CLI is the command line tool that came with the app, and the way a
// terminal comes to find it on this system. The shell sets it when the
// app has a tool beside it: only the program knows where it is. The tests
// and the window check set one of their own.
type CLI interface {
	// Status says how the tool stands. It changes nothing.
	Status() clitool.Status
	// Install has a terminal find the tool. why is what the system tells
	// the user if it asks for an administrator's password.
	Install(why string) error
	// Remove takes that back.
	Remove(why string) error
}

// cliReply is the answer to /api/cli and to its two steps: how the tool
// stands now, and why a step did not work.
type cliReply struct {
	clitool.Status
	Error string `json:"error,omitempty"` // in the language the session speaks
}

func (a *App) cliRoutes(mux *http.ServeMux) {
	// The system may ask for a password, and waits as long as the user
	// does: not under the session's lock.
	answer := func(step func(tool CLI, folder string) error, failed func(reason error) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			tool := a.CLI
			if tool == nil {
				reply(w, fail("This copy of the app came without its command line tool"), http.StatusNotImplemented)
				return
			}
			var err error
			if step != nil {
				err = step(tool, filepath.Dir(tool.Status().Place))
			}
			out, status := cliReply{Status: tool.Status()}, 0
			// A user who turns the system's question down knows why nothing happened.
			if err != nil && !errors.Is(err, clitool.ErrCancelled) {
				out.Error, status = failed(err), http.StatusInternalServerError
			}
			reply(w, out, status)
		}
	}
	mux.HandleFunc("GET /api/cli", answer(nil, nil))
	mux.HandleFunc("POST /api/cli/install", answer(
		func(tool CLI, folder string) error {
			return tool.Install(say("session.cli.install.why", "brr wants to put a link to its command line tool in {folder}.", "Shown by macOS in the dialog that asks for an administrator's password, after Install is chosen in the command line tool dialog; brr is the app's name, {folder} the folder the link goes in, such as /usr/local/bin.", "folder", folder))
		},
		func(reason error) string {
			return say("session.cli.install.failed", "The command line tool could not be installed: {reason}", "Shown in the command line tool dialog when Install did not work; {reason} is what the system said, in its own words.", "reason", reason)
		}))
	mux.HandleFunc("POST /api/cli/remove", answer(
		func(tool CLI, folder string) error {
			return tool.Remove(say("session.cli.remove.why", "brr wants to remove the link to its command line tool from {folder}.", "Shown by macOS in the dialog that asks for an administrator's password, after Remove is chosen in the command line tool dialog; brr is the app's name, {folder} the folder the link is in, such as /usr/local/bin.", "folder", folder))
		},
		func(reason error) string {
			return say("session.cli.remove.failed", "The command line tool could not be removed: {reason}", "Shown in the command line tool dialog when Remove did not work; {reason} is what the system said, in its own words.", "reason", reason)
		}))
}
