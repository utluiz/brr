package gui

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"brr/core"
)

// Where a Linux desktop keeps what the tree offers: the folders of the
// home, which carry the names of the system's language, and the places
// where disks and network shares are mounted.

// homeFolders lists the folders of a Linux home that the desktop names
// (Desktop, Documents and so on), as user-dirs.dirs has them. A home with
// no such file gets the English names.
func homeFolders(home string, env func(string) string) []string {
	config := env("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	file, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	if err != nil {
		out := []string{}
		for _, name := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos"} {
			out = append(out, filepath.Join(home, name))
		}
		return out
	}
	named := map[string]string{}
	for _, line := range strings.Split(string(file), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		value = strings.TrimSpace(value)
		if !found || len(value) < 2 || !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, `"`) {
			continue
		}
		value = unescaped(value[1 : len(value)-1])
		if rest, relative := strings.CutPrefix(value, "$HOME"); relative {
			value = filepath.Join(home, rest)
		}
		// A folder set to the home itself is one the desktop has switched off.
		if filepath.IsAbs(value) && filepath.Clean(value) != filepath.Clean(home) {
			named[strings.TrimSpace(key)] = filepath.Clean(value)
		}
	}
	out := []string{}
	for _, key := range []string{"XDG_DESKTOP_DIR", "XDG_DOCUMENTS_DIR", "XDG_DOWNLOAD_DIR", "XDG_PICTURES_DIR", "XDG_MUSIC_DIR", "XDG_VIDEOS_DIR"} {
		if path, ok := named[key]; ok {
			out = append(out, path)
		}
	}
	return out
}

// unescaped takes the backslashes of a shell's double quotes out of s.
func unescaped(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// mountFolders lists the folders where a Linux desktop mounts disks and
// network shares: one per user for removable disks, /mnt for what is
// mounted by hand, and the shares the file manager has connected.
func mountFolders(env func(string) string) []string {
	out := []string{}
	name := env("USER")
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	if name != "" {
		out = append(out, filepath.Join("/media", name), filepath.Join("/run/media", name))
	}
	out = append(out, "/mnt")
	if dir := env("XDG_RUNTIME_DIR"); dir != "" {
		out = append(out, filepath.Join(dir, "gvfs"))
	}
	return out
}

// mounted lists what is mounted in the folders given.
func mounted(folders []string) []Place {
	out := []Place{}
	for _, folder := range folders {
		entries, err := os.ReadDir(folder)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !core.IsHidden(e) {
				out = append(out, Place{shareName(e.Name()), filepath.Join(folder, e.Name())})
			}
		}
	}
	return out
}

// shareName says a share that the file manager has connected the way a
// person would: "photos (nas)" for smb-share:server=nas,share=photos. Any
// other name is left alone.
func shareName(name string) string {
	_, list, found := strings.Cut(name, ":")
	if !found || !strings.Contains(list, "=") {
		return name
	}
	parts := map[string]string{}
	for _, part := range strings.Split(list, ",") {
		if key, value, ok := strings.Cut(part, "="); ok {
			parts[key] = value
		}
	}
	host := parts["server"]
	if host == "" {
		host = parts["host"]
	}
	switch {
	case host == "":
		return name
	case parts["share"] != "":
		return parts["share"] + " (" + host + ")"
	}
	return host
}
