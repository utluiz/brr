// brr, the window. Go provides the native window, the menu bar, the
// context menus, the icons of the files and the folder dialog; everything
// else is package gui, which the pages call.
//
//	brr-gui                  open the window
//	brr-gui FOLDER           open the window on a folder, or on the folder that holds a file; an app that is open shows it instead
//	brr-gui --check          try the pages in the system's web view, without a window, and report
//	brr-gui --shots DIR      with --check: save pictures of the hidden window in DIR
//	brr-gui --serve ADDR     development: serve the pages to a browser, no window; it prints the address to open
//	brr-gui --pages DIR      development: read the pages from DIR, so an edit shows on reload
//	brr-gui --version        print the version and when it was built
//
// --probe-icons is for --serve itself: see systemIcons. --read-text is for
// the window itself: see text.go.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"brr/core"
	"brr/gui"
	"brr/platform"
	"brr/platform/clitool"
)

// version and built are set at build time: see the build task in mise.toml.
// built is the moment of the build in UTC, as 2026-12-28T14:03:07Z.
//
// appID is set for Linux alone: the name the application has on the
// desktop, such as com.example.brr. A window is matched by it with the
// desktop entry of the same name, which gives it its icon. A build that
// was not stamped gets a name that Wails makes up, and no icon.
var (
	version = "dev"
	built   = ""
	appID   = ""
)

// about is what the About screen shows of this program. A build that was
// not stamped, such as `go run`, says when its file was written.
func about() gui.About {
	moment := built
	if moment == "" {
		if exe, err := os.Executable(); err == nil {
			if info, err := os.Stat(exe); err == nil {
				moment = info.ModTime().UTC().Format(time.RFC3339)
			}
		}
	}
	return gui.About{Version: version, Built: moment}
}

func main() {
	serve := flag.String("serve", "", "development: serve the pages at this address (such as 127.0.0.1:5175) instead of opening a window")
	dir := flag.String("pages", "", "development: read the pages from this folder (gui/frontend) instead of the copies built in")
	check := flag.Bool("check", false, "try the pages in the system's web view, without showing a window, and report")
	show := flag.Bool("version", false, "print the version")
	probe := flag.Bool("probe-icons", false, "internal: exit with status 0 if the system hands out icons here")
	reads := flag.Bool("read-text", false, "internal: read the text of the pictures asked for on the standard input, for the window")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: %s-gui [options] [FOLDER]\n\nFOLDER is the folder to show: a file stands for the folder that holds it.\n\n", core.ProgramName)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *show {
		fmt.Printf("%s %s (built %s)\n", core.ProgramName, version, about().Built)
		return
	}
	if *probe {
		if _, err := platform.Icon("txt", false, 16); err != nil {
			os.Exit(1)
		}
		return
	}
	if *reads {
		readTextFor(os.Stdin, os.Stdout)
		return
	}

	pages := gui.Frontend()
	if *dir != "" {
		pages = os.DirFS(*dir)
	}
	if *check {
		os.Exit(runCheck(pages))
	}
	session := gui.New(core.StateDir())
	session.About = about()
	session.SetSystemLanguages(systemLanguages()) // language_*.go
	start := given(flag.Args())                   // arrive.go
	if *serve != "" {
		if start != "" {
			session.Open(folderOf(start))
		}
		// Only this machine may connect: the pages can rename files.
		host, _, err := net.SplitHostPort(*serve)
		if err != nil || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
			log.Fatal("--serve takes a local address, such as 127.0.0.1:5175")
		}
		// Only the browser that opens the address printed here: it carries
		// the token of this run. See gui.WithToken.
		token := gui.NewToken()
		fmt.Fprintf(os.Stderr, "brr pages at http://%s/?token=%s (development; no window)\n", *serve, token)
		if systemIcons() {
			session.Icon = platform.Icon
		}
		server := &http.Server{Addr: *serve, Handler: localOnly(*serve, gui.WithToken(token, session.Handler(pages))), ReadHeaderTimeout: 10 * time.Second}
		log.Fatal(server.ListenAndServe())
	}

	// The command line tool that came with the app, if one did: the menu
	// then offers to have a terminal find it. See gui/cli.go.
	if exe, err := os.Executable(); err == nil {
		if tool, found := clitool.Beside(exe); found {
			session.CLI = clitool.New(tool)
		}
	}
	allowFront() // explorer_windows.go
	s := newShell(session, pages, false, nil, start)
	s.addMenus()
	session.Menu = s.menus.show
	if err := s.app.Run(); err != nil {
		log.Fatal(err)
	}
}

// localOnly answers a request only when it is addressed by a local name
// of this machine and the port of address, so no web site can reach the
// pages under a name of its own. A browser may open any of the names.
func localOnly(address string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(address)
	local := map[string]bool{address: true}
	for _, name := range []string{"127.0.0.1", "localhost", "::1"} {
		local[net.JoinHostPort(name, port)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !local[r.Host] {
			http.Error(w, "this address is not served", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// systemIcons reports whether this process can ask the system for icons.
// Without a window server (a sandbox, a bare build machine) macOS ends a
// process that asks, so another process asks first. The window needs no
// such care: it has a window server, or it would not be there.
func systemIcons() bool {
	self, err := os.Executable()
	return err == nil && exec.Command(self, "--probe-icons").Run() == nil
}

// shell is the application, its one window and the session they show.
type shell struct {
	app     *application.App
	window  *application.WebviewWindow
	session *gui.App
	menus   *menus
	// radios are the entries of the menu bar of which one in a group is
	// marked. Linux needs them: see showMenuBar.
	radios []*application.MenuItem
	// hidden is true in the check: the window never comes to the front.
	hidden bool
	// ready is closed once the window is made: see arrive.
	ready chan struct{}
}

// newShell makes the application and its window. hidden and wrap are for
// the check: no window shows, the application stays in the background, and
// wrap sees every request of the web view.
//
// start is the path the program was started with, "" for none: its folder
// is the one the window shows. If the app is open already, that app shows
// it and this program ends here: see arrive.go. The check has a name of its
// own, and runs beside an app that is open.
func newShell(session *gui.App, pages fs.FS, hidden bool, wrap func(http.Handler) http.Handler, start string) *shell {
	session.About = about()
	ours := session.Handler(pages)
	if wrap != nil {
		ours = wrap(ours)
	}
	// Wails serves only its own script. Its file server is not used for the
	// pages: it redirects, and it takes the first folder with an index.html
	// for the root, which here is one of the modes.
	wails := application.BundledAssetFileServer(pages)
	mac := application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}
	if hidden {
		// A background process: no Dock icon, and it never comes to the front.
		mac.ActivationPolicy = application.ActivationPolicyAccessory
	}
	s := &shell{session: session, hidden: hidden, ready: make(chan struct{})}
	app := application.New(application.Options{
		Name: core.ProgramName,
		Icon: appIcon(),
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/wails/") {
				wails.ServeHTTP(w, r)
				return
			}
			ours.ServeHTTP(w, r)
		})},
		Mac:            mac,
		Linux:          application.LinuxOptions{ApplicationID: appID},
		SingleInstance: s.oneWindow(start),
	})
	if start != "" {
		session.Open(folderOf(start))
	}
	saved, kept := session.Window()
	window := app.Window.NewWithOptions(placed(application.WebviewWindowOptions{
		Title:  gui.Tagline,
		Hidden: hidden,
		// The mode's own page. "/" would also get there, but one step later.
		URL:                gui.ModeURL(session.Mode()),
		UseApplicationMenu: true,
	}, saved, kept))
	s.app, s.window, s.menus = app, window, newMenus(app, window, runtime.GOOS)
	tr, spoken = session.T, session.Lang // language.go
	s.keepPlace()
	s.keepZoom()
	s.keepTheme()
	if runtime.GOOS == "linux" {
		// A page that has loaded has a window, and so a menu bar: see markRadios.
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { go s.markRadios() })
	}
	session.Icon = func(ext string, folder bool, size int) ([]byte, error) {
		return application.InvokeSyncWithResultAndError(func() ([]byte, error) { return platform.Icon(ext, folder, size) })
	}
	session.Browse = func() (string, bool) {
		path, err := app.Dialog.OpenFile().SetTitle(tr("dialog.open.folder.title", "Choose a folder", "Title of the system's dialog that opens from File → Open Folder… or from the Browse… button, to pick the folder to show.")).
			CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
		return path, err == nil && path != ""
	}
	session.PickFile = func(dir string) (string, bool) {
		path, err := app.Dialog.OpenFile().SetTitle(tr("dialog.open.file.title", "Choose a file", "Title of the system's dialog that opens from Browse… beside a rule's file field, to pick one file.")).SetDirectory(dir).
			CanChooseFiles(true).CanChooseDirectories(false).PromptForSingleSelection()
		return path, err == nil && path != ""
	}
	session.SaveFile = func(name string) (string, bool) {
		path, err := app.Dialog.SaveFile().SetMessage(tr("dialog.save.rules.message", "Save the rules as a config file", "Message at the top of the system's save dialog that opens from Save… in the AI dialog.")).SetFilename(name).
			CanCreateDirectories(true).PromptForSingleSelection()
		return path, err == nil && path != ""
	}
	// AI assist with a service on the internet: its key is the system's to
	// keep, and the page where one is made opens in the user's browser.
	session.Keys = platform.Keys{}
	session.OpenURL = app.Browser.OpenURL
	// The page number of a scanned page is read with the system's reader
	// of text in pictures, where it has one: see text.go.
	if platform.CanReadText() {
		session.ReadText, session.ReadTextWell = textReader(false), textReader(true)
	}
	s.listen() // arrive.go
	close(s.ready)
	return s
}

// modeWait is how long an entry of View → Mode waits for the page to go.
const modeWait = 3 * time.Second

// switchMode shows another mode, as an entry of View → Mode does. The page
// is asked, and goes there as for its own list of the modes: it first saves
// what it has not saved yet (modeSwitcher in shell.js). A page that the
// shell takes away cannot be relied on to send its last changes: WebView2
// does not let it. The rules stay: they live in the session. It reports
// whether the session is in the mode: a page that is still loading does
// not hear.
func (s *shell) switchMode(id string) bool {
	if s.session.Mode() == id {
		return true
	}
	s.app.Event.Emit("mode-" + id)
	for deadline := time.Now().Add(modeWait); s.session.Mode() != id; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			return false
		}
	}
	return true
}

// highlight changes how the list finds what changes in a name: what the
// entries of View → Highlight Changes do. The page asks for the list again.
func (s *shell) highlight(id string) {
	if s.session.SetHighlight(id) {
		s.app.Event.Emit("highlight")
	}
}

func (s *shell) addMenus() {
	app, session := s.app, s.session
	emit := func(event string) func(*application.Context) {
		return func(*application.Context) { app.Event.Emit(event) }
	}
	mod := "Ctrl"
	if runtime.GOOS == "darwin" {
		mod = "Cmd"
	}

	menu := app.NewMenu()
	s.radios = nil
	radio := func(menu *application.Menu, label string, marked bool) *application.MenuItem {
		item := menu.AddRadio(label, marked)
		s.radios = append(s.radios, item)
		return item
	}
	aboutEntry := tr("menu.app.about", "About brr", "Entry of the app's own menu on a Mac, of the Help menu elsewhere; opens the About dialog; brr is the app's name.")
	// Check for Updates… sits next to About: the page asks the session, which
	// asks GitHub, and says what it found. See gui/update.go.
	updatesEntry := tr("menu.app.check_updates", "Check for Updates…", "Entry of the app's own menu on a Mac, of the Help menu elsewhere; asks whether a later version of the app has been released, and opens a dialog that says so.")
	// Command Line Tool… has a terminal find the tool that came with the
	// app, or says how. An app without one has no such entry. See gui/cli.go.
	toolEntry := tr("menu.app.cli", "Command Line Tool…", "Entry of the app's own menu on a Mac, of the Help menu elsewhere; opens the dialog that makes brr, the app's program for the terminal, answer to its name there.")
	if runtime.GOOS == "darwin" {
		// The application menu, as the AppMenu role builds it, except that
		// About opens our own screen and not the system's panel.
		own := menu.AddSubmenu(core.ProgramName)
		own.Add(aboutEntry).OnClick(emit("about"))
		own.Add(updatesEntry).OnClick(emit("updates"))
		own.AddSeparator()
		if session.CLI != nil {
			own.Add(toolEntry).OnClick(emit("cli"))
			own.AddSeparator()
		}
		addRole(own, application.ServicesMenu)
		own.AddSeparator()
		addRole(own, application.Hide)
		addRole(own, application.HideOthers)
		addRole(own, application.UnHide)
		own.AddSeparator()
		addRole(own, application.Quit)
	}
	file := menu.AddSubmenu(tr("menu.file", "File", "Title of the File menu of the menu bar; its entries open a folder, the import/export dialog and the AI dialog."))
	file.Add(tr("menu.file.open_folder", "Open Folder…", "Entry of the File menu; opens the system's folder dialog and lists the items of the folder chosen.")).SetAccelerator(mod + "+O").OnClick(func(*application.Context) {
		if path, ok := session.Browse(); ok {
			session.Open(path)
			app.Event.Emit("opened")
		}
	})
	file.Add(tr("menu.file.import_export", "Import / Export Rules…", "Entry of the File menu; opens the dialog that shows the rules as text, to copy out or to paste in.")).SetAccelerator(mod + "+E").OnClick(emit("transfer"))
	// AI assist: the page asks a model for rules and shows what they would do. See gui/assist.go.
	file.Add(tr("menu.file.assist", "Create Rules with AI…", "Entry of the File menu; opens the dialog where a request in plain words becomes rules, written by an AI model.")).SetAccelerator(mod + "+K").OnClick(emit("assist"))
	s.addExplorerEntry(file) // Windows alone: explorer_windows.go
	if runtime.GOOS == "linux" {
		// A Linux program ends from its File menu, with a key of its own.
		file.AddSeparator()
		file.Add(tr("menu.file.quit", "Quit", "Entry of the File menu on Linux: closes the app.")).SetAccelerator("Ctrl+Q").OnClick(func(*application.Context) { app.Quit() })
	}
	editMenu(menu.AddSubmenu(tr("menu.edit", "Edit", "Title of the Edit menu of the menu bar, with Undo, Redo, Cut, Copy, Paste, Select All and Select None.")), emit) // keys.go

	// View → Mode: one entry per mode, like the modes of a calculator, in
	// the order of their keys: Cmd+1, Cmd+2, Cmd+3. The page acts on the key
	// and on the entry (modeSwitcher in shell.js); see shortcut and switchMode.
	view := menu.AddSubmenu(tr("menu.view", "View", "Title of the View menu of the menu bar: the modes, the zoom, Theme, Language and Refresh; a noun, how the window looks."))
	marks := map[string]*application.MenuItem{}
	marked := func(id string) {
		if mark := marks[id]; mark != nil {
			mark.SetChecked(true)
		}
	}
	for _, mode := range gui.ModesByKey() {
		marks[mode.ID] = shortcut(radio(view, named(gui.ModeTitle(mode)), mode.ID == session.Mode()), mode.Key).OnClick(func(*application.Context) {
			if !s.switchMode(mode.ID) {
				marked(session.Mode()) // the page did not go: the mark goes back to where the app is
			}
		})
	}
	// The window has a list of the modes too: the menu marks what it chose.
	session.ModeChanged = marked
	view.AddSeparator()
	zoom := func(change string) func(*application.Context) {
		return func(*application.Context) { s.zoom(change) }
	}
	shortcut(view.Add(tr("menu.view.actual_size", "Actual Size", "Entry of the View menu; shows the window's contents at their normal size again, after Zoom In or Zoom Out.")), "0").OnClick(zoom(gui.ZoomReset))
	shortcut(view.Add(tr("menu.view.zoom_in", "Zoom In", "Entry of the View menu; shows the window's contents one size larger.")), "plus").OnClick(zoom(gui.ZoomIn))
	shortcut(view.Add(tr("menu.view.zoom_out", "Zoom Out", "Entry of the View menu; shows the window's contents one size smaller.")), "-").OnClick(zoom(gui.ZoomOut))
	view.AddSeparator()
	// View → Theme: the system's, light or dark. See theme.go.
	theme := view.AddSubmenu(tr("menu.view.theme", "Theme", "Submenu of the View menu; chooses the colours of the window: the system's, light or dark."))
	for _, choice := range gui.Themes {
		radio(theme, named(gui.ThemeTitle(choice)), choice.ID == session.Theme()).OnClick(func(*application.Context) { s.theme(choice.ID) })
	}
	// View → Language: the system's, or one of the app's. Each is named in
	// its own words, so it can be found from any other. See language.go.
	language := view.AddSubmenu(tr("menu.view.language", "Language", "Submenu of the View menu; lists the languages the window can speak, each in its own words, and the system's."))
	for _, choice := range gui.Languages {
		title := choice.Title
		if choice.ID == gui.LanguageSystem {
			title = named(gui.SystemLanguage)
		}
		radio(language, title, choice.ID == session.Language()).OnClick(func(*application.Context) { s.language(choice.ID) })
	}
	// View → Highlight Changes: what each rule did to a name, or the old
	// name compared with the new one. See gui/highlight.go.
	highlight := view.AddSubmenu(tr("menu.view.highlight", "Highlight Changes", "Submenu of the View menu; chooses how the list finds what changes in a name: by what each rule did, or by comparing the old name with the new one."))
	for _, choice := range gui.Highlights {
		radio(highlight, named(gui.HighlightTitle(choice)), choice.ID == session.Highlight()).OnClick(func(*application.Context) { s.highlight(choice.ID) })
	}
	view.AddSeparator()
	view.Add(tr("menu.view.refresh", "Refresh", "Entry of the View menu; reads the folder again and brings the list and the folder tree up to date.")).SetAccelerator(mod + "+R").OnClick(emit("refresh"))

	actions := menu.AddSubmenu(tr("menu.actions", "Actions", "Title of the menu of the menu bar with Rename, Undo Rename and Reset All Rules: things to do, not the rules' actions."))
	shortcut(actions.Add(tr("menu.actions.rename", "Rename", "Entry of the Actions menu; gives the selected items their new names (verb).")), "Enter").OnClick(emit("rename"))
	// Its key is Undo's, of the Edit menu, when the list has the keyboard:
	// a system shows a key next to one entry only.
	// It is Undo Update when the last run wrote into files: the window's
	// button says the same.
	undoEntry := func() string {
		if session.UndoUpdates() {
			return tr("menu.actions.undo_update", "Undo Update", "Entry of the Actions menu, in place of Undo Rename, when the last run wrote into the files themselves, as when it wrote the tags of songs; gives the files back what they held and the names they had before it. Update is a noun here.")
		}
		return tr("menu.actions.undo_rename", "Undo Rename", "Entry of the Actions menu; gives the items back the names they had before the last rename.")
	}
	undo := actions.Add(undoEntry()).OnClick(emit("undo-rename"))
	var naming sync.Mutex // one at a time: the name that stays is of what the session says last
	session.UndoChanged = func() {
		naming.Lock()
		defer naming.Unlock()
		undo.SetLabel(undoEntry())
	}
	actions.AddSeparator()
	actions.Add(tr("menu.actions.reset_rules", "Reset All Rules", "Entry of the Actions menu; clears every rule, so that no name changes.")).OnClick(emit("reset-rules"))
	if runtime.GOOS == "darwin" {
		windowMenu(menu)
	}
	if runtime.GOOS != "darwin" {
		// Windows and Linux have no application menu: About sits in Help,
		// last, as their programs have it.
		help := menu.AddSubmenu(tr("menu.help", "Help", "Title of the Help menu of the menu bar on Windows and Linux; it holds Command Line Tool…, Check for Updates… and About brr."))
		if session.CLI != nil {
			help.Add(toolEntry).OnClick(emit("cli"))
			help.AddSeparator()
		}
		help.Add(updatesEntry).OnClick(emit("updates"))
		help.Add(aboutEntry).OnClick(emit("about"))
	}
	app.Menu.Set(menu)
	if runtime.GOOS == "linux" {
		s.showMenuBar(menu)
	}
}

// showMenuBar hands the menu bar to the window. On Linux a window has a
// bar of its own, made when the window opens: one that is written again,
// as for another language, is not shown until the window is given it.
func (s *shell) showMenuBar(menu *application.Menu) {
	s.window.SetMenu(menu)
	s.markRadios()
}

// markRadios marks the entry of each group that is the marked one. GTK
// takes the mark of a group from its first entry alone, when the bar is
// made, so the marks are set again once the bar is there.
func (s *shell) markRadios() {
	for _, item := range s.radios {
		if item.Checked() {
			item.SetChecked(true)
		}
	}
}
