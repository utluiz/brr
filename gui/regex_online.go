package gui

import (
	"net/http"
	"net/url"
	"strings"
)

// The libraries of patterns on the internet that the pattern editor
// offers. Each one is searched on its own page: the app opens that page
// in the browser, with the words that were typed in its address, and asks
// the library nothing itself.
//
// None of them is asked by the app: a library whose search answers a
// program as well either says in its terms that no other product may use
// it without permission, or wants a cookie first, and none gives its
// patterns a licence. See docs/decisions.md.

// OnlineLibrary is a library of patterns on the internet that anyone may
// search without an account.
type OnlineLibrary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is where the browser goes, and so where the words go.
	Host string `json:"host"`
	// About says in a sentence what the library holds.
	About string `json:"about"`

	// home is the library's page; search is its search page, to which the
	// words are added.
	home, search string
}

// onlineLibraries lists the libraries, in the language the session speaks.
// There are none where the app cannot open a page.
func (a *App) onlineLibraries() []OnlineLibrary {
	if a.OpenURL == nil {
		return []OnlineLibrary{}
	}
	return []OnlineLibrary{
		{ID: "regex101", Name: "regex101", Host: "regex101.com",
			About: say("session.regex.online.regex101", "A large library of patterns that its users share and rate, for many kinds of regular expression.", "Sentence of the Online tab of the pattern editor about the website regex101, a library of regular expressions."),
			home:  "https://regex101.com/library", search: "https://regex101.com/library?search="},
		{ID: "regexlib", Name: "RegExLib", Host: "regexlib.com",
			About: say("session.regex.online.regexlib", "A long-standing library of patterns, each with examples of what it matches and what it does not.", "Sentence of the Online tab of the pattern editor about the website RegExLib, a library of regular expressions."),
			home:  "https://regexlib.com/Search.aspx", search: "https://regexlib.com/Search.aspx?c=-1&m=-1&ps=20&k="},
		{ID: "ihateregex", Name: "iHateRegex", Host: "ihateregex.io",
			About: say("session.regex.online.ihateregex", "A small set of common patterns, each with an explanation.", "Sentence of the Online tab of the pattern editor about the website iHateRegex, a collection of regular expressions."),
			home:  "https://ihateregex.io/", search: "https://ihateregex.io/?q="},
	}
}

// page is the address the browser is sent to for these words: the
// library's search page, or its first page when there are none.
func (l OnlineLibrary) page(words string) string {
	words = strings.Join(strings.Fields(words), " ")
	if words == "" {
		return l.home
	}
	return l.search + url.QueryEscape(words)
}

func (a *App) onlineRoutes(mux *http.ServeMux) {
	// A library's search page. The address is the app's own, with the
	// words in it: a page cannot have the app open another.
	mux.HandleFunc("POST /api/regex/online/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Library string `json:"library"`
			Query   string `json:"query"`
		}
		if err := decodeBody(r, &in); err != nil {
			reply(w, fail("The request could not be read: "+err.Error()), http.StatusBadRequest)
			return
		}
		for _, library := range a.onlineLibraries() {
			if library.ID != in.Library {
				continue
			}
			address := library.page(in.Query)
			if err := a.OpenURL(address); err != nil {
				reply(w, fail(say("session.regex.online.failed", "The page could not be opened: {reason}", "Shown in the Online tab of the pattern editor when the web page of a library cannot be opened in the browser; {reason} is what the system said.", "reason", err)), http.StatusInternalServerError)
				return
			}
			reply(w, map[string]string{"opened": address}, 0)
			return
		}
		reply(w, fail("There is no library called "+in.Library), http.StatusBadRequest)
	})
}
