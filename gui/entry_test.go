package gui

import (
	"strings"
	"testing"
)

// The entry that the system's file manager shows for the app is in the
// system's language: the words of the catalogue of the language that suits
// the first language the system prefers, and English for any other.
func TestTheFileManagersEntryIsInTheSystemsLanguage(t *testing.T) {
	if got := Entry(English); got != fileManagerEntry.Text || got == "" {
		t.Errorf("in English the entry is %q, want %q", got, fileManagerEntry.Text)
	}
	for _, language := range Languages[2:] {
		want := translations[language.ID][fileManagerEntry.ID]
		if got := Entry(language.ID); want == "" || got != want {
			t.Errorf("%s: the entry is %q, and its catalogue says %q", language.ID, got, want)
		}
	}
	for tags, want := range map[string]string{
		"":            English,
		"en-GB":       English,
		"fr-FR":       English,
		"fr-FR,es-ES": English, // the first one decides
		"es-MX,en":    "es",
		"pt-PT":       "pt-BR",
		"pt_BR":       "pt-BR",
	} {
		var system []string
		if tags != "" {
			system = strings.Split(tags, ",")
		}
		if got := LanguageFor(system); got != want {
			t.Errorf("a system that prefers %q: the app's language is %q, want %q", tags, got, want)
		}
		if got := Entry(LanguageFor(system)); got != Entry(want) {
			t.Errorf("a system that prefers %q: the entry is %q, want %q", tags, got, Entry(want))
		}
	}
}
