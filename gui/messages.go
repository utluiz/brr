package gui

import (
	"strconv"
	"strings"
	"sync"

	"brr/core"
)

// Message is a text of the app as the code writes it: its id, its English
// words, and what it is, for whoever translates it.
type Message = core.Message

func message(id, text, about string) Message { return Message{ID: id, Text: text, About: about} }

// In returns a message in a language, with its values in it: "name", value
// for each {name} of the words.
func In(lang string, m Message, values ...any) string {
	if m.Text == "" {
		return ""
	}
	return core.Said(wordsOf(lang), m, values...)
}

// wordsOf gives the words a language has for a message, for the engine to
// say what it reports in that language: a reason inside a message is a
// message too.
func wordsOf(lang string) func(Message) string {
	return func(m Message) string { return Words(lang, m.ID, m.Text) }
}

// phrase returns a message in the language the session speaks.
func phrase(m Message, values ...any) string { return In(speaking(), m, values...) }

// The lists of the app hold English words too: the engine's actions and
// tokens, the modes, the themes. Each of those is a message as well. Its
// id is its place in its list, such as action.replace.find.help, and its
// explanation is written here, once for the whole list.
//
// A text that several places of the engine's lists share, such as the help
// of ignore_case in every action that has it, is one message: the first
// place names it. listMessages lists them all.

// actionName is a type of step in a few words: "remove prefix".
func actionName(kind string) Message {
	return message("action."+part(kind), stepName(kind),
		"Name of the rule "+kind+", in lower case, at the start of the one-line summary of a step; the step's main value follows it in quotes.")
}

func actionHelp(info *core.ActionInfo) Message { return info.HelpMessage() }

func fieldHelp(info *core.ActionInfo, field core.Field) Message {
	owner := shared()[sharedText{"field", field.Name, field.Help}]
	if owner == "" {
		owner = info.Type
	}
	return message("action."+part(owner)+"."+part(field.Name)+".help", field.Help,
		"What the value "+field.Name+" of the rule "+owner+" is, as a hint beside its field; other rules with the same value say the same.")
}

func tokenHelp(info *core.TokenInfo) Message {
	return message("token."+parts(info.Name)+".help", info.Help,
		"What the token {"+info.Name+"} stands for, in the list that completes tokens in a text field.")
}

// tokenLabel is what a token reads from inside a file, in a word or two.
func tokenLabel(info *core.TokenInfo) Message {
	return message("token."+parts(info.Name)+".label", info.Label(),
		"Short name of what the token {"+info.Name+"} reads from inside a file, in the dialog that lists the tags of a file, beside the value: "+info.Help+".")
}

func tokenOption(info *core.TokenInfo) Message {
	owner := shared()[sharedText{"option", "", info.Option}]
	if owner == "" {
		owner = info.Name
	}
	return message("token."+parts(owner)+".option", info.Option,
		"What may follow the colon in {"+owner+":…}, in the list that completes tokens; other tokens with the same option say the same.")
}

func tokenExample(info *core.TokenInfo, example core.OptionExample) Message {
	owner := shared()[sharedText{"example", example.Value, example.Help}]
	if owner == "" {
		owner = info.Name
	}
	return message("token."+parts(owner)+".example."+inWords(example.Value), example.Help,
		"What {"+owner+":"+example.Value+"} gives, beside that way of writing the token in the list that completes tokens.")
}

func tokenGroup(group string) Message {
	return message("token_group."+part(group), group, "Heading over a group of tokens in the list that completes tokens in a text field.")
}

// ModeTitle is the name of a mode.
func ModeTitle(mode Mode) Message {
	return message("mode."+part(mode.ID), mode.Title, "Name of a mode of the window, in the View menu and in the window's list of modes.")
}

func modeDescription(mode Mode) Message {
	return message("mode."+part(mode.ID)+".description", mode.Description,
		"What the mode "+mode.Title+" is, in one line under its name in the window's list of modes.")
}

// ThemeTitle is the name of a theme.
func ThemeTitle(theme Choice) Message {
	if theme.ID == ThemeSystem {
		return message("theme.system", theme.Title, "Entry of the View → Theme menu that follows the light or dark appearance of the system.")
	}
	return message("theme."+part(theme.ID), theme.Title, "Entry of the View → Theme menu: an appearance of the window.")
}

// HighlightTitle is the name of a way to mark what changes in a name.
func HighlightTitle(way Choice) Message {
	id := way.ID
	if id == HighlightRules {
		id = "rules" // the way that is not written down
	}
	return message("highlight."+part(id), way.Title,
		"Entry of the View → Highlight Changes menu: how the file list marks what changes in a name.")
}

// SystemLanguage is the entry of the languages that follows the system.
// The others are named in their own words, in every language.
var SystemLanguage = message("language.system", Languages[0].Title, "Entry of the View → Language menu that follows the language of the system.")

func dateHeading(id, text string) Message {
	return message("dateformat.group."+id, text, "Heading over a group of date formats in the list of date formats.")
}

func dateNote(id, text string) Message {
	return message("dateformat.note."+id, text,
		"Note beside a date format in the list of date formats: who writes dates this way, or what the format is good for.")
}

// sharedText is a text of the engine's lists that more than one place may
// have: the help of a field (by the field's name), the option of a token,
// an example of an option (by the value it shows).
type sharedText struct{ kind, name, text string }

// shared tells which action or token names such a text: the first that
// has it, in the order of the engine's lists.
var shared = sync.OnceValue(func() map[sharedText]string {
	first := map[sharedText]string{}
	note := func(text sharedText, owner string) {
		if _, taken := first[text]; !taken && text.text != "" {
			first[text] = owner
		}
	}
	for _, info := range core.Actions() {
		for _, field := range info.Fields {
			note(sharedText{"field", field.Name, field.Help}, info.Type)
		}
	}
	for _, info := range core.Tokens() {
		note(sharedText{"option", "", info.Option}, info.Name)
		for _, example := range info.Examples {
			note(sharedText{"example", example.Value, example.Help}, info.Name)
		}
	}
	return first
})

// listMessages lists the messages of the lists, the empty ones left out.
func listMessages() []Message {
	var all []Message
	add := func(messages ...Message) {
		for _, m := range messages {
			if m.Text != "" {
				all = append(all, m)
			}
		}
	}
	for _, info := range core.Actions() {
		add(actionName(info.Type), actionHelp(info))
		for _, field := range info.Fields {
			add(fieldHelp(info, field))
		}
	}
	for _, info := range core.Tokens() {
		add(tokenHelp(info), tokenLabel(info), tokenOption(info), tokenGroup(info.Group))
		for _, example := range info.Examples {
			add(tokenExample(info, example))
		}
	}
	for _, mode := range Modes {
		add(ModeTitle(mode), modeDescription(mode))
	}
	for _, theme := range Themes {
		add(ThemeTitle(theme))
	}
	for _, way := range Highlights {
		add(HighlightTitle(way))
	}
	add(SystemLanguage)
	for _, group := range dateFormatList {
		add(group.title)
		for _, format := range group.formats {
			add(format.note)
		}
	}
	return all
}

// part writes a name as one part of an id: lower case letters, digits and
// the underscore.
func part(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		}
		return '_'
	}, name)
}

// parts is part for a name with dots, such as audio.artist: the dots stay.
func parts(name string) string {
	pieces := strings.Split(name, ".")
	for i := range pieces {
		pieces[i] = part(pieces[i])
	}
	return strings.Join(pieces, ".")
}

// inWords writes a value such as ":-3" as one part of an id, with its
// signs spelled out: colon_minus_3.
func inWords(value string) string {
	signs := map[rune]string{'-': "minus", ':': "colon", '.': "dot", ' ': "space", '_': "underscore", '+': "plus", '/': "slash"}
	var pieces []string
	word := ""
	flush := func() {
		if word != "" {
			pieces = append(pieces, word)
			word = ""
		}
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			word += string(r)
		case signs[r] != "":
			flush()
			pieces = append(pieces, signs[r])
		default:
			flush()
			pieces = append(pieces, "u"+strconv.FormatInt(int64(r), 16))
		}
	}
	flush()
	return strings.Join(pieces, "_")
}
