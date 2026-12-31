package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"brr/gui"
	"brr/platform/launch"
	versions "brr/tools/version"
)

// The downloads for Linux. One pair of programs runs on any distribution
// that has GTK 4 and WebKitGTK 6.0, so there are two forms of it:
//
//	dist/release/brr_<v>_<arch>.deb                for Ubuntu and Debian
//	dist/release/brr-<v>-linux-<arch>.tar.gz       for the others
//	dist/release/brr-cli-<v>-linux-<arch>.tar.gz
//
// Both are written here, byte by byte, so they are made on any system.

// linux maps the build folders to the names of the processors: Debian's,
// and the one users know.
var linux = []struct{ dir, deb, label string }{
	{"linux-amd64", "amd64", "x64"},
	{"linux-arm64", "arm64", "arm64"},
}

const (
	guiName = launch.Program // the app's program beside the CLI, in /usr/bin
	// needs are the packages the app loads when it starts.
	needs = "libc6, libgtk-4-1 (>= 4.8), libwebkitgtk-6.0-4 (>= 2.40)"
	// wants is what the local AI model's helper loads, and what loads the
	// app's entry into the right-click menu of Files: see filesMenu.
	wants   = "libgomp1, python3-nautilus"
	summary = "Rename many files at once"
	// filesMenuName is the file of filesMenu, and filesMenus the folder that
	// python3-nautilus reads for every user.
	filesMenuName = appName + "-nautilus.py"
	filesMenus    = "usr/share/nautilus-python/extensions/"
)

// item is one file of a package: where it goes, what it holds.
type item struct {
	name string // from the root, without a leading slash
	data []byte
	mode int64
}

// packLinux writes the downloads of every processor into release.
func packLinux(release, dist, version, id, icons, noticesPath string) error {
	for _, l := range linux {
		if _, err := linuxDownloads(release, filepath.Join(dist, l.dir), l.deb, l.label, version, id, icons, noticesPath); err != nil {
			return err
		}
	}
	return nil
}

// packLocalLinux makes the downloads of this machine's processor alone, in
// dist/local/. The other downloads are left alone.
func packLocalLinux(dist, version, id, icons, noticesPath string) error {
	dir := filepath.Join(dist, "local")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, l := range linux {
		if l.deb != runtime.GOARCH {
			continue
		}
		made, err := linuxDownloads(dir, filepath.Join(dist, l.dir), l.deb, l.label, version, id, icons, noticesPath)
		if err != nil {
			return err
		}
		for _, file := range made {
			fmt.Println(file)
		}
		return nil
	}
	return fmt.Errorf("there is no Linux build for %s", runtime.GOARCH)
}

// linuxDownloads writes the three downloads of one processor into out and
// returns their paths.
func linuxDownloads(out, built, arch, label, version, id, icons, noticesPath string) ([]string, error) {
	read := func(path string) ([]byte, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%w (run `mise run build` first)", err)
		}
		return data, nil
	}
	cli, err := read(filepath.Join(built, cliName))
	if err != nil {
		return nil, err
	}
	app, err := read(filepath.Join(built, guiName))
	if err != nil {
		return nil, err
	}
	notice, err := read(noticesPath)
	if err != nil {
		return nil, err
	}
	var art []item // the icon in each size, as the icon themes file them
	err = filepath.WalkDir(icons, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		inside, _ := filepath.Rel(icons, path)
		art = append(art, item{"usr/share/icons/hicolor/" + filepath.ToSlash(inside), data, 0o644})
		return nil
	})
	if err != nil || len(art) == 0 {
		return nil, fmt.Errorf("no icons in %s (run `mise run icons` first)", icons)
	}
	when := time.Now()
	if info, err := os.Stat(filepath.Join(built, guiName)); err == nil {
		when = info.ModTime()
	}

	// The package: the programs where every user finds them, the entry of
	// the desktop's list of apps, the icons, and the licences.
	entry := desktopEntry(id, guiName)
	files := append([]item{
		{"usr/bin/" + cliName, cli, 0o755},
		{"usr/bin/" + guiName, app, 0o755},
		{"usr/share/applications/" + id + ".desktop", entry, 0o644},
		{"usr/share/doc/" + appName + "/copyright", notice, 0o644},
		{"usr/share/" + appName + "/apparmor/" + guiName, appArmor(), 0o644},
		{filesMenus + filesMenuName, filesMenu(), 0o644},
	}, art...)
	deb := filepath.Join(out, fmt.Sprintf("%s_%s_%s.deb", appName, version, arch))
	if err := debian(deb, arch, version, files, when); err != nil {
		return nil, err
	}

	// The archive: the same programs in one folder, with how to set them up.
	folder := fmt.Sprintf("%s-%s-linux-%s", appName, version, label)
	inFolder := []item{
		{cliName, cli, 0o755},
		{guiName, app, 0o755},
		{id + ".desktop", entry, 0o644},
		{filesMenuName, filesMenu(), 0o644},
		{notices, notice, 0o644},
		{"README.txt", []byte(strings.NewReplacer("ID", id, "ENTRY", gui.Entry(gui.English)).Replace(readme)), 0o644},
	}
	for _, a := range art {
		if strings.Contains(a.name, "/256x256/") || strings.Contains(a.name, "/scalable/") {
			inFolder = append(inFolder, item{path.Base(a.name), a.data, 0o644})
		}
	}
	archive := filepath.Join(out, folder+".tar.gz")
	if err := writeTarGz(archive, under(folder, inFolder), when); err != nil {
		return nil, err
	}
	cliFolder := fmt.Sprintf("%s-cli-%s-linux-%s", cliName, version, label)
	cliArchive := filepath.Join(out, cliFolder+".tar.gz")
	if err := writeTarGz(cliArchive, under(cliFolder, []item{{cliName, cli, 0o755}, {notices, notice, 0o644}}), when); err != nil {
		return nil, err
	}
	return []string{deb, archive, cliArchive}, nil
}

// under puts items in a folder.
func under(folder string, items []item) []item {
	out := make([]item, len(items))
	for i, it := range items {
		out[i] = item{folder + "/" + it.name, it.data, it.mode}
	}
	return out
}

// desktopEntry lists the app among the desktop's apps. The file is named
// after the app's id, by which the desktop matches a window with it and
// gives the window the icon. Its words are English: the app's other
// languages are in the catalogue of package gui, which is for the window.
//
// %f is a folder, or a file, that the app is asked to open: it shows the
// folder. The entry names no kind of file that the app opens, so that no
// desktop takes the app for the one that opens folders.
func desktopEntry(id, program string) []byte {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\nType=Application\nName=" + appName + "\n")
	b.WriteString("GenericName=Bulk File Renamer\nComment=" + summary + "\n")
	b.WriteString("Exec=" + program + " %f\nIcon=" + appName + "\nTerminal=false\n")
	b.WriteString("Categories=Utility;FileTools;GTK;\nKeywords=rename;files;batch;\n")
	b.WriteString("StartupNotify=true\nStartupWMClass=" + id + "\n")
	return []byte(b.String())
}

// filesMenu is the app's entry in the right-click menu of Files (Nautilus),
// the file manager of Ubuntu: for the items selected, and for the folder
// that a window shows. Files has no list of such entries to add a line to:
// it loads this script, through the package python3-nautilus, when it
// starts. The script starts the app with the first of the items.
//
// The entry is in the system's language. Files asks the script for the
// words, so the script holds them in every language of the app, and reads
// the system's language as the app does: languagesOf, in cmd/brr-gui, and
// gui.LanguageFor.
func filesMenu() []byte {
	english, _ := json.Marshal(gui.Entry(gui.English))
	words := map[string]string{}
	for _, language := range gui.Languages[2:] {
		words[baseLanguage(language.ID)] = gui.Entry(language.ID)
	}
	others, _ := json.Marshal(words) // written as JSON, which Python reads as its own
	return []byte(`# ` + appName + `: the app's entry in the right-click menu of Files (Nautilus), for
# the items selected and for the folder that a window shows. Files loads it
# when it starts, through the package python3-nautilus.
import os
import subprocess
import threading

from gi.repository import GObject, Nautilus

# What the menu calls the entry: in English, and in the app's other
# languages, each by its name without a region.
ENTRY = ` + string(english) + `
ENTRIES = ` + string(others) + `


def tag(locale):
    # "pt-BR" of "pt_BR.UTF-8@euro". C and POSIX name no language.
    name = locale.split(".")[0].split("@")[0]
    return "" if name in ("", "C", "POSIX") else name.replace("_", "-")


def label():
    # The entry in the system's language, which is read as the app reads
    # it: the locale, and before it the languages of LANGUAGE, which do not
    # count in the C locale. The first of them decides: a language the app
    # does not have gets English.
    locale = next((value for value in map(os.environ.get, ("LC_ALL", "LC_MESSAGES", "LANG")) if value), "")
    if not tag(locale):
        return ENTRY
    tags = [tag(entry) for entry in os.environ.get("LANGUAGE", "").split(":")] + [tag(locale)]
    first = next(name for name in tags if name)
    return ENTRIES.get(first.split("-")[0].lower(), ENTRY)


def start(path):
    # The app shows a folder, and the folder that holds a file.
    app = subprocess.Popen(["` + guiName + `", path], start_new_session=True,
                           stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    # Waited for, so that the app leaves nothing behind when it ends.
    threading.Thread(target=app.wait, daemon=True).start()


class BrrMenu(GObject.GObject, Nautilus.MenuProvider):
    def entry(self, name, location):
        path = location.get_path() if location else None
        if not path:
            return []  # a place that is on no disk of this computer, such as the trash
        item = Nautilus.MenuItem(name=name, label=label())
        item.connect("activate", lambda *_: start(path))
        return [item]

    # Files 43 and later pass the items alone; before, its window came first.
    def get_file_items(self, *args):
        files = args[-1]
        return self.entry("BrrMenu::items", files[0].get_location()) if files else []

    def get_background_items(self, *args):
        return self.entry("BrrMenu::folder", args[-1].get_location())
`)
}

// baseLanguage is a language without its region, in lower case: "pt" of
// "pt-BR". The app matches a system's language to one of its own by it.
func baseLanguage(id string) string {
	base, _, _ := strings.Cut(strings.ToLower(id), "-")
	return base
}

// appArmor is the profile that lets the web view start on Ubuntu 23.10 and
// later. Its sandbox makes a user namespace, which Ubuntu denies to a
// program that has no profile allowing it. The profile confines nothing.
func appArmor() []byte {
	return []byte(`# brr: the web view's sandbox needs a user namespace.
abi <abi/4.0>,
include <tunables/global>

profile ` + guiName + ` /usr/bin/` + guiName + ` flags=(unconfined) {
  userns,

  include if exists <local/` + guiName + `>
}
`)
}

// The profile is put in place only on a system whose AppArmor knows the
// rule: an older one would refuse the file.
const postinst = `#!/bin/sh
set -e
if [ "$1" = "configure" ] && [ -e /etc/apparmor.d/abi/4.0 ]; then
    cp /usr/share/brr/apparmor/brr-gui /etc/apparmor.d/brr-gui
    if command -v apparmor_parser >/dev/null 2>&1; then
        apparmor_parser -r /etc/apparmor.d/brr-gui 2>/dev/null || true
    fi
fi
exit 0
`

const postrm = `#!/bin/sh
set -e
if [ "$1" = "remove" ] || [ "$1" = "purge" ]; then
    if [ -e /etc/apparmor.d/brr-gui ]; then
        if command -v apparmor_parser >/dev/null 2>&1; then
            apparmor_parser -R /etc/apparmor.d/brr-gui 2>/dev/null || true
        fi
        rm -f /etc/apparmor.d/brr-gui
    fi
fi
exit 0
`

// readme is the README of the archive. ID stands for the name of the
// desktop entry, and ENTRY for the entry of Files' menu, in English as the
// rest is.
const readme = `brr for Linux

brr-gui is the app, brr the command line tool.

The app needs GTK 4 (4.8 or later) and WebKitGTK 6.0 (2.40 or later):

  Fedora      sudo dnf install gtk4 webkitgtk6.0
  Arch        sudo pacman -S gtk4 webkitgtk-6.0
  openSUSE    sudo zypper install libgtk-4-1 libwebkitgtk-6_0-4
  Debian      use the .deb download, which also sets up what follows

To list the app among the desktop's apps, for this user:

  install -Dm755 brr brr-gui -t ~/.local/bin
  install -Dm644 ID.desktop -t ~/.local/share/applications
  install -Dm644 brr.svg -t ~/.local/share/icons/hicolor/scalable/apps

To use brr in a terminal with the programs left in this folder, choose
Help > Command Line Tool... in the app: it links brr into ~/.local/bin.

To have "ENTRY" in the right-click menu of Files (Nautilus), for
this user, install the package python3-nautilus, then:

  install -Dm644 brr-nautilus.py -t ~/.local/share/nautilus-python/extensions
  nautilus -q

Ubuntu 23.10 and later stop the app's web view unless the app has an
AppArmor profile: the .deb download installs one.

The licences of what brr is built with are in THIRD-PARTY-NOTICES.txt.
`

// debianVersion is the version as Debian orders it: 1.2.3~rc.1 for the
// release candidate 1.2.3-rc.1, which is then older than 1.2.3.
func debianVersion(version string) string {
	if number, err := versions.Parse(version); err == nil {
		return number.Debian()
	}
	return version
}

// debian writes a .deb: an ar archive of the format's version, the
// package's description with its scripts, and its files.
func debian(out, arch, version string, files []item, when time.Time) error {
	size := 0
	var sums strings.Builder
	for _, f := range files {
		size += len(f.data)
		fmt.Fprintf(&sums, "%x  %s\n", md5.Sum(f.data), f.name)
	}
	control := fmt.Sprintf(`Package: %s
Version: %s
Architecture: %s
Maintainer: %s
Installed-Size: %d
Depends: %s
Recommends: %s
Section: utils
Priority: optional
Description: %s
 A bulk file renamer: one engine, driven by a window, a command line
 tool or a config file. The package holds the app (brr-gui) and the
 command line tool (brr).
`, appName, debianVersion(version), arch, appName, (size+1023)/1024, needs, wants, summary)
	about, err := tarGz([]item{
		{"control", []byte(control), 0o644},
		{"md5sums", []byte(sums.String()), 0o644},
		{"postinst", []byte(postinst), 0o755},
		{"postrm", []byte(postrm), 0o755},
	}, when)
	if err != nil {
		return err
	}
	data, err := tarGz(files, when)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for _, member := range []struct {
		name string
		data []byte
	}{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", about}, {"data.tar.gz", data}} {
		// name, time, owner, group, mode and size, each padded with spaces.
		fmt.Fprintf(&b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", member.name, when.Unix(), 0, 0, "100644", len(member.data))
		b.Write(member.data)
		if len(member.data)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return os.WriteFile(out, b.Bytes(), 0o644)
}

func writeTarGz(out string, files []item, when time.Time) error {
	data, err := tarGz(files, when)
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

// tarGz packs the items, and the folders they are in, as root's: what a
// package's files are once installed.
func tarGz(files []item, when time.Time) ([]byte, error) {
	var b bytes.Buffer
	zipped := gzip.NewWriter(&b)
	w := tar.NewWriter(zipped)
	header := func(name string, kind byte, mode int64, size int) error {
		return w.WriteHeader(&tar.Header{Name: "./" + name, Typeflag: kind, Mode: mode, Size: int64(size),
			ModTime: when, Uname: "root", Gname: "root", Format: tar.FormatGNU})
	}
	folders := map[string]bool{}
	for _, f := range files {
		for dir := path.Dir(f.name); dir != "."; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	dirs := make([]string, 0, len(folders))
	for dir := range folders {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs) // a folder before what is in it
	if err := header("", tar.TypeDir, 0o755, 0); err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if err := header(dir+"/", tar.TypeDir, 0o755, 0); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		if err := header(f.name, tar.TypeReg, f.mode, len(f.data)); err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := zipped.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
