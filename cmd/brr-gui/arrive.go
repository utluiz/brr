package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// A folder can be handed to the app from outside its window:
//
//   - named when the app is started: brr-gui FOLDER, which is what the file
//     manager's right-click menu and the command line tool's `brr gui` run;
//   - by a start of the app while it is open: that start hands its folder
//     to the window that is there, and ends;
//   - on a Mac by the system, which starts no second app: Finder's Services
//     menu (service_darwin.go) and `open -a`.
//
// A file stands for the folder that holds it.

// handed is the name under which a start that finds the app open passes
// its path on to it.
const handed = "path"

// given returns the path that the program was started with, in full: ""
// when it was started with none.
func given(args []string) string {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return ""
	}
	path := args[0]
	if runtime.GOOS == "windows" {
		path = driveRoot(path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// driveRoot mends the root of a drive as it comes from Explorer's menu.
// Explorer writes it as "D:\", in quotes, and Windows then reads the last
// two characters as a quote that belongs to the path: D:" is what the
// program is started with. No name on Windows has a quote in it.
func driveRoot(path string) string {
	if rest, found := strings.CutSuffix(path, `"`); found {
		return rest + `\`
	}
	return path
}

// folderOf returns the folder to show for a path: the path itself when it
// is a folder, the folder that holds it when it is a file.
func folderOf(path string) string {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return filepath.Dir(path)
	}
	return path
}

// instanceName is the name of the variable of the environment that gives
// the app another name among the programs that run. The check sets it: it
// is no app that a start should find, and it starts the program again under
// that name to see the folder handed over. See check_arrive.go.
const instanceName = "BRR_INSTANCE"

// instance names the app among the programs that run, so that a start
// finds the one that is open. A run from source is another app: it leaves
// the installed one alone.
func instance() string {
	if name := os.Getenv(instanceName); name != "" {
		return name
	}
	if version == "dev" {
		return "brr.dev"
	}
	return "brr.app"
}

// oneWindow makes the app the only one of its name: a start that finds it
// open hands over the path it was started with, and ends inside
// application.New.
func (s *shell) oneWindow(path string) *application.SingleInstanceOptions {
	return &application.SingleInstanceOptions{
		UniqueID:       instance(),
		AdditionalData: map[string]string{handed: path},
		OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
			go s.arrive(data.AdditionalData[handed])
		},
	}
}

// listen takes what the system itself hands to the app. On a Mac that is
// how a folder comes from Finder and from `open -a`.
func (s *shell) listen() {
	s.app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(event *application.ApplicationEvent) {
		go s.arrive(event.Context().Filename())
	})
	provideService(s) // service_darwin.go
}

// arrive shows the folder of a path that was handed over, and brings the
// window to the front: whoever handed it over asked for the app. With no
// path the window comes to the front as it is.
func (s *shell) arrive(path string) {
	<-s.ready // a path can come before the window is made
	if path != "" {
		s.session.Open(folderOf(path))
		s.app.Event.Emit("opened")
	}
	if s.hidden {
		return // the check stays out of the user's way
	}
	if s.window.IsMinimised() {
		s.window.UnMinimise()
	}
	s.window.Show()
	s.window.Focus()
}
