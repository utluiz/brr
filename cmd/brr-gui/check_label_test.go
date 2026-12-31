package main

import "testing"

// A button of Windows shows its label as a sentence: the check expects
// what the pages make of a label there.
func TestSentenceCase(t *testing.T) {
	for label, want := range map[string]string{
		"Undo Rename":      "Undo rename",
		"Update 2 Items":   "Update 2 items",
		"Rename":           "Rename",
		"Export as YAML":   "Export as YAML",
		"Do not ask again": "Do not ask again",
		"":                 "",
	} {
		if got := sentenceCase(label); got != want {
			t.Errorf("%q: got %q, want %q", label, got, want)
		}
	}
}
