package ai

import (
	"regexp"
	"sort"
	"strings"
)

// Offer is one model of a service's list, with what the list says about
// it. Most lists say little: a name and a date. What is not said is left
// empty, and then it rules nothing out.
type Offer struct {
	ID       string
	Created  int64    // when it came out, in seconds since 1970
	Ends     bool     // the service has set a day to switch it off
	Inactive bool     // listed, and not run
	Free     bool     // asked without cost
	Output   []string // what it gives: "text", "image"…
	Takes    []string // the fields of a request it takes
}

// Shown is how many models of a service are offered.
const Shown = 10

// Few picks the models worth offering for rules out of all a service
// lists, which may be hundreds: the ones that answer in text, are not on
// their way out, are not a dated copy of another one listed and, where the
// list says so, can be held to a schema. The ones in keep, the service's
// own model first, stay whatever the list says and come first; then the
// ones without cost, the ones of the same family as the service's own,
// and the newest. At most Shown are returned.
//
// It is a guess from names and dates, since that is all most lists give.
// A model it leaves out can still be asked by its name.
func Few(offers []Offer, keep ...string) []string {
	listed := map[string]Offer{}
	var all []Offer
	for _, offer := range offers {
		offer.ID = strings.TrimPrefix(offer.ID, "models/") // Google lists them so
		if _, twice := listed[offer.ID]; offer.ID == "" || twice {
			continue
		}
		listed[offer.ID] = offer
		all = append(all, offer)
	}
	first, family := map[string]int{}, ""
	for i, id := range keep {
		if _, seen := first[id]; !seen {
			first[id] = i
		}
		if family == "" {
			family = familyOf(id)
		}
	}
	var out []Offer
	for _, offer := range all {
		_, kept := first[offer.ID]
		_, copied := listed[undated(offer.ID)]
		if kept || (suits(offer) && !copied) {
			out = append(out, offer)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ai, akept := first[a.ID]
		bi, bkept := first[b.ID]
		switch {
		case akept || bkept:
			return akept && (!bkept || ai < bi)
		case a.Free != b.Free:
			return a.Free
		case (familyOf(a.ID) == family) != (familyOf(b.ID) == family):
			return familyOf(a.ID) == family
		case a.Created != b.Created:
			return a.Created > b.Created
		}
		return a.ID > b.ID // a later version has the later name, mostly
	})
	if len(out) > Shown {
		out = out[:Shown]
	}
	ids := make([]string, len(out))
	for i, offer := range out {
		ids[i] = offer.ID
	}
	return ids
}

// notText are the words in a model's name that tell it is not one to ask
// for rules in text: it speaks, listens, draws, searches, judges or turns
// text into numbers, or it is asked in another way than a chat.
var notText = map[string]bool{
	"audio": true, "codex": true, "computer": true, "dall": true, "diarize": true, "guard": true,
	"healthcare": true, "image": true, "imagen": true, "live": true, "lyria": true, "moderation": true,
	"ocr": true, "realtime": true, "research": true, "robotics": true, "safeguard": true, "search": true,
	"sora": true, "speech": true, "transcribe": true, "translate": true, "tts": true, "veo": true,
	"video": true, "whisper": true,
}

// suits says whether a model is one to offer, by what its list says.
func suits(offer Offer) bool {
	if offer.Ends || offer.Inactive {
		return false
	}
	for _, word := range parts(offer.ID) {
		if notText[word] || strings.HasPrefix(word, "embed") || strings.HasPrefix(word, "rerank") {
			return false
		}
	}
	if offer.Output != nil && (len(offer.Output) != 1 || offer.Output[0] != "text") {
		return false
	}
	if offer.Takes != nil {
		held := false
		for _, field := range offer.Takes {
			held = held || field == "structured_outputs" || field == "response_format"
		}
		return held
	}
	return true
}

// parts are the words of a model's name.
func parts(id string) []string {
	return strings.FieldsFunc(strings.ToLower(id), func(r rune) bool { return strings.ContainsRune("-/.:_ ", r) })
}

// familyOf is the first word of a model's name: gpt, gemini, claude.
func familyOf(id string) string {
	if words := parts(id); len(words) > 0 {
		return words[0]
	}
	return ""
}

// dated finds the date or build number at the end of a model's name:
// gpt-5.5-2026-04-23, claude-haiku-4-5-20251001, gemini-2.0-flash-001.
var dated = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8}|\d{3,4})$`)

// undated is the name a dated copy is a copy of, or "" for a name with no
// date.
func undated(id string) string {
	if at := dated.FindStringIndex(id); at != nil {
		return id[:at[0]]
	}
	return ""
}

// named are all the models of a list, by name: what a server of the
// user's own offers, which holds only what the user put there.
func named(offers []Offer) []string {
	seen := map[string]bool{}
	var ids []string
	for _, offer := range offers {
		if id := strings.TrimPrefix(offer.ID, "models/"); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
