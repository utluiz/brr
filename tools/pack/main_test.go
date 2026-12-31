package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"brr/gui"
	"brr/platform/clitool"
)

// must stops the test when a step of its setup fails.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// program writes a minimal 64-bit Mach-O file: a header, the load commands
// given as words, and some content.
func program(t *testing.T, name string, cpu macho.Cpu, sub uint32, commands ...[]uint32) string {
	t.Helper()
	var loads bytes.Buffer
	for _, words := range commands {
		must(t, binary.Write(&loads, binary.LittleEndian, words))
	}
	var b bytes.Buffer
	must(t, binary.Write(&b, binary.LittleEndian, []uint32{macho.Magic64, uint32(cpu), sub, uint32(macho.TypeExec), uint32(len(commands)), uint32(loads.Len()), 0, 0}))
	b.Write(loads.Bytes())
	b.WriteString("content of " + name)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUniversal(t *testing.T) {
	arm := program(t, "arm", macho.CpuArm64, 0)
	intel := program(t, "intel", macho.CpuAmd64, 3|0x80000000) // with a flag in the top byte
	out := filepath.Join(t.TempDir(), "both")
	if err := universal(out, arm, intel); err != nil {
		t.Fatal(err)
	}

	fat, err := macho.OpenFat(out)
	if err != nil {
		t.Fatal(err)
	}
	defer fat.Close()
	if len(fat.Arches) != 2 {
		t.Fatalf("got %d programs, want 2", len(fat.Arches))
	}
	whole, _ := os.ReadFile(out)
	for i, want := range []struct {
		cpu  macho.Cpu
		sub  uint32
		path string
	}{{macho.CpuArm64, 0, arm}, {macho.CpuAmd64, 3, intel}} {
		arch := fat.Arches[i]
		if arch.Cpu != want.cpu || arch.SubCpu != want.sub {
			t.Errorf("program %d is for %v/%d, want %v/%d", i, arch.Cpu, arch.SubCpu, want.cpu, want.sub)
		}
		if arch.Offset%(1<<14) != 0 {
			t.Errorf("program %d starts at %d, not on a 16 KB boundary", i, arch.Offset)
		}
		thin, _ := os.ReadFile(want.path)
		if got := whole[arch.Offset : arch.Offset+arch.Size]; !bytes.Equal(got, thin) {
			t.Errorf("program %d was changed", i)
		}
	}
	if info, _ := os.Stat(out); info.Mode()&0o111 == 0 {
		t.Error("the result cannot be executed")
	}

	if err := universal(out, arm, filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "mise run build") {
		t.Errorf("a missing program should point at the build, got %v", err)
	}
}

func TestBundleCarriesTheIconAndTheCLI(t *testing.T) {
	dir := t.TempDir()
	notice, icon := filepath.Join(dir, "notices"), filepath.Join(dir, "icon.icns")
	must(t, os.WriteFile(notice, []byte("licences"), 0o644))
	must(t, os.WriteFile(icon, []byte("icns, the picture"), 0o644))
	app := filepath.Join(dir, "brr.app")
	programs, tools := []string{program(t, "app", macho.CpuArm64, 0)}, []string{program(t, "cli", macho.CpuArm64, 0)}
	if err := bundle(app, "1.2.3", "com.acme.brr", "13.0", notice, icon, programs, tools); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(app, "Contents/Resources/AppIcon.icns")); string(got) != "icns, the picture" {
		t.Errorf("the icon in the bundle is %q", got)
	}
	// The app's menu finds the CLI where the bundle keeps it: Command Line Tool….
	tool, found := clitool.Beside(filepath.Join(app, "Contents/MacOS/brr"))
	if got, _ := os.ReadFile(tool); !found || !strings.HasSuffix(tool, "brr.app/Contents/Helpers/brr") || !strings.HasSuffix(string(got), "content of cli") {
		t.Errorf("the CLI of the bundle: found %v at %q, holding %q", found, tool, got)
	}
	if info, err := os.Stat(tool); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("the CLI of the bundle cannot be run: %v", err)
	}
	// What Finder calls the app's service is there for each language but English.
	for _, language := range gui.Languages[2:] {
		file := filepath.Join(app, "Contents/Resources", language.ID+".lproj", "ServicesMenu.strings")
		if got, _ := os.ReadFile(file); !bytes.Equal(got, serviceNames(language.ID)) || len(got) == 0 {
			t.Errorf("%s is %q", file, got)
		}
	}
	if _, err := os.Stat(filepath.Join(app, "Contents/Resources", gui.English+".lproj")); err == nil {
		t.Error("English has a table of its own: Info.plist has its words")
	}
	err := bundle(app, "1.2.3", "com.acme.brr", "13.0", notice, filepath.Join(dir, "missing"), programs, tools)
	if err == nil || !strings.Contains(err.Error(), "mise run icons") {
		t.Errorf("a missing icon should point at the icons task, got %v", err)
	}
}

func TestPackLocal(t *testing.T) {
	var signed []string
	defer func(before func(string) error) { sign = before }(sign)
	sign = func(path string) error { signed = append(signed, filepath.Base(path)); return nil }

	dist := t.TempDir()
	icon := filepath.Join(dist, "icon.icns")
	must(t, os.WriteFile(filepath.Join(dist, notices), []byte("licences"), 0o644))
	must(t, os.WriteFile(icon, []byte("icns"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dist, "release"), 0o755))
	must(t, os.WriteFile(filepath.Join(dist, "release", "brr-1.0.0-macos.dmg"), []byte("a download"), 0o644))

	icons := filepath.Join(dist, "hicolor")
	if runtime.GOOS == "linux" {
		return // linux_test.go
	}
	if runtime.GOOS != "darwin" {
		if err := pack(dist, "1.2.3", "com.acme.brr", icon, icons, true); err == nil || !strings.Contains(err.Error(), "macOS") {
			t.Fatalf("away from macOS and Linux it should say that it packs on macOS, got %v", err)
		}
		return
	}
	err := pack(dist, "1.2.3", "com.acme.brr", icon, icons, true)
	if err == nil || !strings.Contains(err.Error(), "mise run package:local") {
		t.Fatalf("with nothing built it should point at the task, got %v", err)
	}

	// The programs of this Mac's processor, each with the oldest macOS it runs on.
	built := filepath.Join(dist, "macos-"+runtime.GOARCH)
	must(t, os.MkdirAll(built, 0o755))
	cpu := map[string]macho.Cpu{"arm64": macho.CpuArm64, "amd64": macho.CpuAmd64}[runtime.GOARCH]
	must(t, os.Rename(program(t, "cli", cpu, 0, []uint32{0x32, 24, 1, 12 << 16, 15 << 16, 0}), filepath.Join(built, "brr")))
	must(t, os.Rename(program(t, "app", cpu, 0, []uint32{0x32, 24, 1, 13 << 16, 15 << 16, 0}), filepath.Join(built, "brr-gui")))
	if err := pack(dist, "1.2.3", "com.acme.brr", icon, icons, true); err != nil {
		t.Fatal(err)
	}

	local := filepath.Join(dist, "local")
	if got, _ := os.ReadFile(filepath.Join(local, "brr")); !strings.HasSuffix(string(got), "content of cli") {
		t.Errorf("the CLI in dist/local is %q", got)
	}
	fat, err := macho.OpenFat(filepath.Join(local, "brr.app/Contents/MacOS/brr"))
	if err != nil {
		t.Fatal(err)
	}
	defer fat.Close()
	if len(fat.Arches) != 1 || fat.Arches[0].Cpu != cpu {
		t.Errorf("the app holds %d programs, the first for %v; want one, for %v", len(fat.Arches), fat.Arches[0].Cpu, cpu)
	}
	plist, _ := os.ReadFile(filepath.Join(local, "brr.app/Contents/Info.plist"))
	for _, want := range []string{"com.acme.brr", "1.2.3", "13.0"} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist lacks %s", want)
		}
	}
	// The CLI in the app is signed before the app, whose signature covers it.
	if got := strings.Join(signed, " "); got != "brr brr brr.app" {
		t.Errorf("signed: %s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(local, "brr.app/Contents/Helpers/brr")); !strings.HasSuffix(string(got), "content of cli") {
		t.Errorf("the CLI in the app is %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dist, "release", "brr-1.0.0-macos.dmg")); string(got) != "a download" {
		t.Errorf("the downloads were touched: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dist, "macos-universal")); err == nil {
		t.Error("it made dist/macos-universal")
	}
}

func TestMinMacOS(t *testing.T) {
	// LC_BUILD_VERSION: command, size, platform, oldest macOS, SDK, tools.
	arm := program(t, "arm", macho.CpuArm64, 0, []uint32{0x32, 24, 1, 12<<16 | 3<<8, 15 << 16, 0})
	// LC_VERSION_MIN_MACOSX: command, size, oldest macOS, SDK.
	intel := program(t, "intel", macho.CpuAmd64, 3, []uint32{0x24, 16, 10<<16 | 15<<8, 15 << 16})
	if got, err := minMacOS(arm, intel); err != nil || got != "12.3" {
		t.Errorf("got %q, %v; want 12.3", got, err)
	}
	if got, err := minMacOS(intel); err != nil || got != "10.15" {
		t.Errorf("got %q, %v; want 10.15", got, err)
	}
	if _, err := minMacOS(program(t, "bare", macho.CpuArm64, 0)); err == nil {
		t.Error("a program without a version should be an error")
	}
}

func TestInfoPlist(t *testing.T) {
	// Read the plist back as key and value pairs.
	values := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(infoPlist("1.2.3", "com.acme.brr", "12.0")))
	d.Strict = true
	var key, element string
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			element = token.Name.Local
			if element == "true" {
				values[key] = "true"
			}
		case xml.CharData:
			switch element {
			case "key":
				key = string(token)
			case "string":
				values[key] = string(token)
			}
		case xml.EndElement:
			element = ""
		}
	}
	for key, want := range map[string]string{
		"CFBundleExecutable":                "brr",
		"CFBundleIconFile":                  "AppIcon",
		"CFBundleIdentifier":                "com.acme.brr",
		"CFBundleLocalizations":             "pt-BR", // the last of en, es, pt-BR
		"CFBundlePackageType":               "APPL",
		"CFBundleShortVersionString":        "1.2.3",
		"CFBundleVersion":                   "1.2.3",
		"LSMinimumSystemVersion":            "12.0",
		"NSHighResolutionCapable":           "true",
		"NSNetworkVolumesUsageDescription":  "brr lists and renames the files in the folder you choose.",
		"NSDocumentsFolderUsageDescription": "brr lists and renames the files in the folder you choose.",
		"NSAppleEventsUsageDescription":     "brr asks Finder to show Get Info for the items you choose.",
		// The service: what Finder's menu calls it, the message the app
		// answers to, the app's name as the port, and files and folders alike.
		"default":         "Rename with brr",
		"NSMessage":       "renameWithBrr",
		"NSPortName":      "brr",
		"NSSendFileTypes": "public.item",
	} {
		if values[key] != want {
			t.Errorf("%s = %q, want %q", key, values[key], want)
		}
	}
	// A service with no condition is listed switched off: the empty one switches it on.
	if plist := string(infoPlist("1.2.3", "com.acme.brr", "12.0")); !strings.Contains(plist, "<key>NSRequiredContext</key>\n\t\t\t<dict/>") {
		t.Errorf("the service sets no condition, so macOS would list it switched off:\n%s", plist)
	}
}

// Finder shows the app's service in the system's language: for each
// language of the app but English, the bundle has a table in which macOS
// finds the words by the English ones of Info.plist.
func TestTheServiceIsNamedInEveryLanguage(t *testing.T) {
	english := gui.Entry(gui.English)
	if plist := string(infoPlist("1.2.3", "com.acme.brr", "12.0")); !strings.Contains(plist, "<key>default</key>\n\t\t\t\t<string>"+english+"</string>") {
		t.Fatalf("Info.plist does not call the service %q", english)
	}
	if len(gui.Languages[2:]) == 0 {
		t.Fatal("the app has no language but English")
	}
	for _, language := range gui.Languages[2:] {
		table := serviceNames(language.ID)
		var read struct {
			Keys   []string `xml:"dict>key"`
			Values []string `xml:"dict>string"`
		}
		if err := xml.Unmarshal(table, &read); err != nil {
			t.Fatalf("%s: %v\n%s", language.ID, err, table)
		}
		if want := gui.Entry(language.ID); len(read.Keys) != 1 || len(read.Values) != 1 || read.Keys[0] != english || read.Values[0] != want {
			t.Errorf("%s: the table says %q for %q, want %q for %q", language.ID, read.Values, read.Keys, want, english)
		}
		if runtime.GOOS != "darwin" {
			continue // plutil is a tool of macOS
		}
		// macOS itself reads the table, and finds the same in it.
		file := filepath.Join(t.TempDir(), servicesTable)
		must(t, os.WriteFile(file, table, 0o644))
		out, err := exec.Command("plutil", "-convert", "json", "-o", "-", file).Output()
		if err != nil {
			t.Errorf("%s: plutil cannot read the table: %v\n%s", language.ID, err, out)
			continue
		}
		var seen map[string]string
		if err := json.Unmarshal(out, &seen); err != nil || len(seen) != 1 || seen[english] != gui.Entry(language.ID) {
			t.Errorf("%s: macOS reads the table as %s (%v)", language.ID, out, err)
		}
	}
}

// macOS itself reads the plist: its own tool finds nothing wrong with it.
func TestInfoPlistIsOneThatMacOSReads(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("plutil is a tool of macOS")
	}
	file := filepath.Join(t.TempDir(), "Info.plist")
	must(t, os.WriteFile(file, infoPlist("1.2.3", "com.acme.brr", "12.0"), 0o644))
	if out, err := exec.Command("plutil", "-lint", file).CombinedOutput(); err != nil {
		t.Errorf("plutil -lint: %v\n%s", err, out)
	}
}

func TestZipAndChecksums(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool")
	must(t, os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o644))
	out := filepath.Join(dir, "tool.zip")
	if err := zipFiles(out, entry{"brr", tool, 0o755}, entry{"NOTICES.txt", tool, 0o644}); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range archive.File {
		got = append(got, fmt.Sprintf("%s %o", f.Name, f.Mode().Perm()))
	}
	archive.Close()
	if want := "brr 755, NOTICES.txt 644"; strings.Join(got, ", ") != want {
		t.Errorf("zip holds %q, want %q", strings.Join(got, ", "), want)
	}
	if err := zipFiles(filepath.Join(dir, "none.zip"), entry{"x", filepath.Join(dir, "missing"), 0o644}); err == nil {
		t.Error("a missing file should be an error")
	}
	os.Remove(filepath.Join(dir, "none.zip"))

	// The list covers every download, not itself, and a second run is the same.
	for range 2 {
		names, err := checksums(dir)
		if err != nil {
			t.Fatal(err)
		}
		if want := "tool, tool.zip, SHA256SUMS"; strings.Join(names, ", ") != want {
			t.Errorf("checksums cover %q, want %q", strings.Join(names, ", "), want)
		}
	}
	list, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if want := fmt.Sprintf("%x  tool\n", sha256.Sum256([]byte("#!/bin/sh\n"))); !strings.HasPrefix(string(list), want) {
		t.Errorf("SHA256SUMS starts %q, want %q", list, want)
	}
}

// The app's download for Windows holds the CLI in a folder of its own,
// where the app looks for it: both programs are named brr.exe.
func TestWindowsDownloads(t *testing.T) {
	dist := t.TempDir()
	release, noticesPath := filepath.Join(dist, "release"), filepath.Join(dist, notices)
	must(t, os.MkdirAll(release, 0o755))
	must(t, os.WriteFile(noticesPath, []byte("licences"), 0o644))
	if err := packWindows(release, dist, "1.2.3", noticesPath); err == nil {
		t.Error("with nothing built the downloads should not be made")
	}
	for _, w := range windows {
		must(t, os.MkdirAll(filepath.Join(dist, w.dir), 0o755))
		must(t, os.WriteFile(filepath.Join(dist, w.dir, "brr-gui.exe"), []byte("the app for "+w.label), 0o755))
		must(t, os.WriteFile(filepath.Join(dist, w.dir, "brr.exe"), []byte("the cli for "+w.label), 0o755))
	}
	if err := packWindows(release, dist, "1.2.3", noticesPath); err != nil {
		t.Fatal(err)
	}
	// held lists what a zip holds, in its order, and unpacks it.
	held := func(name string) (string, string) {
		t.Helper()
		archive, err := zip.OpenReader(filepath.Join(release, name))
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		dir := t.TempDir()
		var names []string
		for _, f := range archive.File {
			names = append(names, f.Name)
			in, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(in)
			in.Close()
			if err != nil {
				t.Fatal(err)
			}
			must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, filepath.FromSlash(f.Name))), 0o755))
			must(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), data, 0o644))
		}
		return strings.Join(names, ", "), dir
	}
	text := func(parts ...string) string {
		data, _ := os.ReadFile(filepath.Join(parts...))
		return string(data)
	}
	for _, w := range windows {
		names, dir := held("brr-1.2.3-windows-" + w.label + ".zip")
		if want := "brr.exe, bin/brr.exe, " + notices; names != want {
			t.Errorf("the app's zip for %s holds %q, want %q", w.label, names, want)
		}
		// The tool lies where clitool.Beside looks, from the app's program.
		if app, tool := text(dir, "brr.exe"), text(dir, clitool.InFolder, "brr.exe"); app != "the app for "+w.label || tool != "the cli for "+w.label {
			t.Errorf("the app's zip for %s: brr.exe is %q, %s\\brr.exe is %q", w.label, app, clitool.InFolder, tool)
		}
		if got := text(dir, notices); got != "licences" {
			t.Errorf("the app's zip for %s: the notices are %q", w.label, got)
		}
		names, dir = held("brr-cli-1.2.3-windows-" + w.label + ".zip")
		if want := "brr.exe, " + notices; names != want || text(dir, "brr.exe") != "the cli for "+w.label {
			t.Errorf("the CLI's zip for %s holds %q, want %q; brr.exe is %q", w.label, names, want, text(dir, "brr.exe"))
		}
	}
	if left, _ := os.ReadDir(release); len(left) != 2*len(windows) {
		t.Errorf("%d downloads were made, want %d", len(left), 2*len(windows))
	}
}

// A release candidate keeps its whole number where people read it, and
// where a system compares numbers it is older than its release.
func TestAReleaseCandidateIsPacked(t *testing.T) {
	plist := string(infoPlist("1.2.3-rc.1", "com.acme.brr", "12.0"))
	for _, want := range []string{
		"<key>CFBundleShortVersionString</key>\n\t<string>1.2.3-rc.1</string>",
		"<key>CFBundleVersion</key>\n\t<string>1.2.3</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("Info.plist lacks %q:\n%s", want, plist)
		}
	}
	for version, want := range map[string]string{"1.2.3": "1.2.3", "1.2.3-rc.1": "1.2.3~rc.1"} {
		if got := debianVersion(version); got != want {
			t.Errorf("the Debian package of %s has version %s, want %s", version, got, want)
		}
	}
	for _, version := range []string{"", "1.2", "1.2.3-", "v1.2.3", "1.2.3 rc1"} {
		if err := pack(t.TempDir(), version, "com.acme.brr", "", "", true); err == nil || !strings.Contains(err.Error(), "-version") {
			t.Errorf("version %q: got %v, want it refused", version, err)
		}
	}
}
