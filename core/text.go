package core

import (
	"strings"

	"github.com/rivo/uniseg"
)

// chars splits a text into visible characters (grapheme clusters), which is
// the unit every position and count uses.
func chars(s string) []string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	out := make([]string, 0, len(s))
	if ascii {
		for i := 0; i < len(s); i++ {
			// CR LF is one cluster; names never hold it, so bytes are enough.
			out = append(out, s[i:i+1])
		}
		return out
	}
	state := -1
	for len(s) > 0 {
		var cluster string
		cluster, s, _, state = uniseg.FirstGraphemeClusterInString(s, state)
		out = append(out, cluster)
	}
	return out
}

func join(parts []string) string { return strings.Join(parts, "") }

// splitName splits a file name into the name proper and its extension, the
// text after the last dot. A leading dot is part of the name, and folders
// have no extension.
func splitName(name string, isDir bool) (stem, ext string) {
	if isDir {
		return name, ""
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return name, ""
	}
	return name[:dot], name[dot+1:]
}

func joinName(stem, ext string) string {
	if ext == "" {
		return stem
	}
	return stem + "." + ext
}
