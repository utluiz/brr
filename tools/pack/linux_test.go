package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// members reads an ar archive, which a .deb is: its members by name, and
// their names in order.
func members(t *testing.T, path string) (map[string][]byte, []string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		t.Fatalf("%s is no ar archive", path)
	}
	found, order := map[string][]byte{}, []string{}
	for rest := data[8:]; len(rest) > 0; {
		if len(rest) < 60 || string(rest[58:60]) != "`\n" {
			t.Fatalf("%s: a member's header is broken", path)
		}
		name := strings.TrimSpace(string(rest[:16]))
		size, err := strconv.Atoi(strings.TrimSpace(string(rest[48:58])))
		if err != nil || 60+size > len(rest) {
			t.Fatalf("%s: the size of %s is %q", path, name, rest[48:58])
		}
		found[name], order = rest[60:60+size], append(order, name)
		rest = rest[min(len(rest), 60+size+size%2):]
	}
	return found, order
}

// listed reads a .tar.gz: each entry as "name mode owner", and the files' contents.
func listed(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	unzipped, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	contents := map[string]string{}
	for r := tar.NewReader(unzipped); ; {
		h, err := r.Next()
		if err == io.EOF {
			return names, contents
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, fmt.Sprintf("%s %o %s:%s %d:%d", h.Name, h.Mode, h.Uname, h.Gname, h.Uid, h.Gid))
		if h.Typeflag == tar.TypeReg {
			text, _ := io.ReadAll(r)
			contents[h.Name] = string(text)
		}
	}
}

func TestLinuxDownloads(t *testing.T) {
	dist := t.TempDir()
	built, icons, noticesPath := filepath.Join(dist, "linux-"+runtime.GOARCH), filepath.Join(dist, "hicolor"), filepath.Join(dist, notices)
	if _, err := linuxDownloads(dist, built, "arm64", "arm64", "1.2.3", "com.acme.brr", icons, noticesPath); err == nil || !strings.Contains(err.Error(), "mise run build") {
		t.Fatalf("with nothing built it should point at the task, got %v", err)
	}
	for path, text := range map[string]string{
		filepath.Join(built, "brr"):                           "the cli",
		filepath.Join(built, "brr-gui"):                       "the app",
		noticesPath:                                           "licences",
		filepath.Join(icons, "256x256", "apps", "brr.png"):    "png 256",
		filepath.Join(icons, "32x32", "apps", "brr.png"):      "png 32",
		filepath.Join(icons, "scalable", "apps", "brr.svg"):   "svg",
		filepath.Join(dist, "release", "brr-1.0.0-macos.dmg"): "a download",
	} {
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("no Linux build for this processor")
	}
	if err := packLocalLinux(dist, "1.2.3", "com.acme.brr", icons, noticesPath); err != nil {
		t.Fatal(err)
	}
	label := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	local := filepath.Join(dist, "local")

	// The package: Debian's three members, in Debian's order.
	parts, order := members(t, filepath.Join(local, "brr_1.2.3_"+runtime.GOARCH+".deb"))
	if got := strings.Join(order, " "); got != "debian-binary control.tar.gz data.tar.gz" {
		t.Fatalf("the .deb holds: %s", got)
	}
	if string(parts["debian-binary"]) != "2.0\n" {
		t.Errorf("debian-binary is %q", parts["debian-binary"])
	}
	names, about := listed(t, parts["control.tar.gz"])
	if got, want := strings.Join(names, "\n"), "./ 755 root:root 0:0\n./control 644 root:root 0:0\n./md5sums 644 root:root 0:0\n./postinst 755 root:root 0:0\n./postrm 755 root:root 0:0"; got != want {
		t.Errorf("control.tar.gz holds:\n%s\nwant:\n%s", got, want)
	}
	for _, want := range []string{"Package: brr\n", "Version: 1.2.3\n", "Architecture: " + runtime.GOARCH + "\n", "Depends: libc6, libgtk-4-1 (>= 4.8), libwebkitgtk-6.0-4 (>= 2.40)\n", "Recommends: libgomp1\n", "Maintainer: ", "Installed-Size: 1\n", "Description: "} {
		if !strings.Contains(about["./control"], want) {
			t.Errorf("control lacks %q:\n%s", want, about["./control"])
		}
	}
	if !strings.HasSuffix(about["./control"], "\n") || strings.Contains(about["./control"], "\n\n") {
		t.Errorf("control must end with one new line and hold no empty line:\n%q", about["./control"])
	}
	if want := fmt.Sprintf("%x  usr/bin/brr-gui\n", md5.Sum([]byte("the app"))); !strings.Contains(about["./md5sums"], want) {
		t.Errorf("md5sums lacks %q:\n%s", want, about["./md5sums"])
	}
	if !strings.Contains(about["./postinst"], "/etc/apparmor.d/abi/4.0") || !strings.Contains(about["./postrm"], "rm -f /etc/apparmor.d/brr-gui") {
		t.Error("the scripts do not set up and remove the AppArmor profile")
	}
	names, files := listed(t, parts["data.tar.gz"])
	want := `./ 755 root:root 0:0
./usr/ 755 root:root 0:0
./usr/bin/ 755 root:root 0:0
./usr/share/ 755 root:root 0:0
./usr/share/applications/ 755 root:root 0:0
./usr/share/brr/ 755 root:root 0:0
./usr/share/brr/apparmor/ 755 root:root 0:0
./usr/share/doc/ 755 root:root 0:0
./usr/share/doc/brr/ 755 root:root 0:0
./usr/share/icons/ 755 root:root 0:0
./usr/share/icons/hicolor/ 755 root:root 0:0
./usr/share/icons/hicolor/256x256/ 755 root:root 0:0
./usr/share/icons/hicolor/256x256/apps/ 755 root:root 0:0
./usr/share/icons/hicolor/32x32/ 755 root:root 0:0
./usr/share/icons/hicolor/32x32/apps/ 755 root:root 0:0
./usr/share/icons/hicolor/scalable/ 755 root:root 0:0
./usr/share/icons/hicolor/scalable/apps/ 755 root:root 0:0
./usr/bin/brr 755 root:root 0:0
./usr/bin/brr-gui 755 root:root 0:0
./usr/share/applications/com.acme.brr.desktop 644 root:root 0:0
./usr/share/doc/brr/copyright 644 root:root 0:0
./usr/share/brr/apparmor/brr-gui 644 root:root 0:0
./usr/share/icons/hicolor/256x256/apps/brr.png 644 root:root 0:0
./usr/share/icons/hicolor/32x32/apps/brr.png 644 root:root 0:0
./usr/share/icons/hicolor/scalable/apps/brr.svg 644 root:root 0:0`
	if got := strings.Join(names, "\n"); got != want {
		t.Errorf("data.tar.gz holds:\n%s\nwant:\n%s", got, want)
	}
	if files["./usr/bin/brr-gui"] != "the app" || files["./usr/bin/brr"] != "the cli" || files["./usr/share/doc/brr/copyright"] != "licences" {
		t.Error("the programs or the licences are not the ones built")
	}
	entry := files["./usr/share/applications/com.acme.brr.desktop"]
	for _, want := range []string{"[Desktop Entry]\n", "Name=brr\n", "Exec=brr-gui\n", "Icon=brr\n", "StartupWMClass=com.acme.brr\n", "Comment="} {
		if !strings.Contains(entry, want) {
			t.Errorf("the desktop entry lacks %q:\n%s", want, entry)
		}
	}
	if profile := files["./usr/share/brr/apparmor/brr-gui"]; !strings.Contains(profile, "profile brr-gui /usr/bin/brr-gui flags=(unconfined) {") || !strings.Contains(profile, "userns,") {
		t.Errorf("the AppArmor profile is:\n%s", profile)
	}

	// The archives: one folder each, named as the file.
	for name, want := range map[string]string{
		"brr-1.2.3-linux-" + label:     "brr 755, brr-gui 755, com.acme.brr.desktop 644, THIRD-PARTY-NOTICES.txt 644, README.txt 644, brr.png 644, brr.svg 644",
		"brr-cli-1.2.3-linux-" + label: "brr 755, THIRD-PARTY-NOTICES.txt 644",
	} {
		data, err := os.ReadFile(filepath.Join(local, name+".tar.gz"))
		if err != nil {
			t.Fatal(err)
		}
		names, files := listed(t, data)
		var got []string
		for _, entry := range names[2:] { // after ./ and the folder
			fields := strings.Fields(strings.TrimPrefix(entry, "./"+name+"/"))
			got = append(got, fields[0]+" "+fields[1])
		}
		if strings.Join(got, ", ") != want || !strings.HasPrefix(names[1], "./"+name+"/ 755") {
			t.Errorf("%s.tar.gz holds %q in %q, want %q", name, strings.Join(got, ", "), names[1], want)
		}
		if text, ok := files["./"+name+"/README.txt"]; ok && (!strings.Contains(text, "com.acme.brr.desktop") || strings.Contains(text, "ID.desktop")) {
			t.Errorf("README.txt does not name the desktop entry:\n%s", text)
		}
		if files["./"+name+"/brr.png"] != "" && files["./"+name+"/brr.png"] != "png 256" {
			t.Error("the icon of the archive is not the one of 256 pixels")
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dist, "release", "brr-1.0.0-macos.dmg")); string(got) != "a download" {
		t.Errorf("the downloads were touched: %q", got)
	}
}
