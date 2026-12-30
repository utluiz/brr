package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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

func TestBundleCarriesTheIcon(t *testing.T) {
	dir := t.TempDir()
	notice, icon := filepath.Join(dir, "notices"), filepath.Join(dir, "icon.icns")
	must(t, os.WriteFile(notice, []byte("licences"), 0o644))
	must(t, os.WriteFile(icon, []byte("icns, the picture"), 0o644))
	app := filepath.Join(dir, "brr.app")
	if err := bundle(app, "1.2.3", "com.acme.brr", "13.0", notice, icon, program(t, "arm", macho.CpuArm64, 0)); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(app, "Contents/Resources/AppIcon.icns")); string(got) != "icns, the picture" {
		t.Errorf("the icon in the bundle is %q", got)
	}
	err := bundle(app, "1.2.3", "com.acme.brr", "13.0", notice, filepath.Join(dir, "missing"), program(t, "arm", macho.CpuArm64, 0))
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
	if got := strings.Join(signed, " "); got != "brr brr.app" {
		t.Errorf("signed: %s", got)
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
	} {
		if values[key] != want {
			t.Errorf("%s = %q, want %q", key, values[key], want)
		}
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
