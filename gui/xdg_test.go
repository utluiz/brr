package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// notOnWindows skips a test of what a Linux system holds. Its paths start
// with a slash and its mounted shares have a colon in their names, and
// Windows has neither.
func notOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot hold the paths and names of a Linux system")
	}
}

func TestTheFoldersOfALinuxHome(t *testing.T) {
	notOnWindows(t)
	home := t.TempDir()
	env := func(name string) string { return "" }
	want := []string{}
	for _, name := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos"} {
		want = append(want, filepath.Join(home, name))
	}
	if got := homeFolders(home, env); !reflect.DeepEqual(got, want) {
		t.Errorf("with no user-dirs.dirs: %q, want %q", got, want)
	}

	file := `# This file is written by xdg-user-dirs-update
XDG_DESKTOP_DIR="$HOME/Área de Trabalho"
XDG_DOWNLOAD_DIR="$HOME/Downloads"
XDG_TEMPLATES_DIR="$HOME/Modelos"
XDG_PUBLICSHARE_DIR="$HOME/"
XDG_DOCUMENTS_DIR="$HOME/Documentos"
XDG_MUSIC_DIR="$HOME/"
XDG_PICTURES_DIR="/data/Imagens \"2026\""
XDG_VIDEOS_DIR=relative
`
	config := filepath.Join(home, "elsewhere")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "user-dirs.dirs"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	env = func(name string) string {
		if name == "XDG_CONFIG_HOME" {
			return config
		}
		return ""
	}
	want = []string{filepath.Join(home, "Área de Trabalho"), filepath.Join(home, "Documentos"), filepath.Join(home, "Downloads"), `/data/Imagens "2026"`}
	if got := homeFolders(home, env); !reflect.DeepEqual(got, want) {
		t.Errorf("with user-dirs.dirs: %q, want %q", got, want)
	}
}

func TestWhatIsMountedOnLinux(t *testing.T) {
	notOnWindows(t)
	media, shares := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(media, "USB DISK"), filepath.Join(media, ".hidden"), filepath.Join(shares, "smb-share:server=nas.local,share=photos")} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := mounted([]string{media, filepath.Join(media, "missing"), shares})
	want := []Place{
		{"USB DISK", filepath.Join(media, "USB DISK")},
		{"photos (nas.local)", filepath.Join(shares, "smb-share:server=nas.local,share=photos")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mounted: %v, want %v", got, want)
	}

	for name, want := range map[string]string{
		"sftp:host=example.com,user=ana":  "example.com",
		"dav:host=cloud.example,ssl=true": "cloud.example",
		"Backup: 2026":                    "Backup: 2026",
		"a=b":                             "a=b",
		"mtp:host=":                       "mtp:host=",
	} {
		if got := shareName(name); got != want {
			t.Errorf("shareName(%q) = %q, want %q", name, got, want)
		}
	}

	env := func(name string) string { return map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}[name] }
	folders := mountFolders(env)
	if len(folders) < 2 || folders[len(folders)-1] != "/run/user/1000/gvfs" || folders[len(folders)-2] != "/mnt" {
		t.Errorf("mountFolders: %q", folders)
	}
}
