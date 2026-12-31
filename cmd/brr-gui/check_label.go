package main

import (
	"runtime"
	"strings"
	"unicode"
)

// onButton is a label as a button of this system shows it. The pages write
// their labels in title case, the convention of macOS and Linux, and give
// a button of Windows sentence case (cased in shell.js). A step names a
// button as the pages write it, and compares with this.
func onButton(label string) string {
	if runtime.GOOS != "windows" {
		return label
	}
	return sentenceCase(label)
}

// sentenceCase writes a label in title case as a sentence: each word after
// the first loses its capital, unless it is all capitals.
func sentenceCase(label string) string {
	words := strings.Split(label, " ")
	for i, word := range words {
		if letters := []rune(word); i > 0 && len(letters) > 1 && unicode.IsUpper(letters[0]) && unicode.IsLower(letters[1]) {
			words[i] = string(unicode.ToLower(letters[0])) + string(letters[1:])
		}
	}
	return strings.Join(words, " ")
}
