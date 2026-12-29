package core

import (
	"fmt"
	"math/rand"
	"slices"
	"sync"
	"testing"
	"unicode/utf8"
)

// Visible characters that are made of several code points.
const (
	emojiFamily = "\U0001F468\u200d\U0001F469\u200d\U0001F467" // three people joined by U+200D
	emojiHand   = "\U0001F44D\U0001F3FD"                       // a hand with a skin tone
	emojiFlag   = "\U0001F1E7\U0001F1F7"                       // two regional indicators
	emojiKeycap = "1\uFE0F\u20E3"                              // the digit 1 drawn as a key
	eAcute      = "e\u0301"                                    // é stored as e and an accent
)

var setB = []string{"case", "strip", "clean", "crop", "move_part", "swap", "rearrange", "truncate", "pad", "renumber",
	"replace_list", "extension", "sanitize", "transliterate", "unicode_normalize", "decode", "reformat_date"}

func TestSetBIsRegisteredInOrder(t *testing.T) {
	var got []string
	for _, info := range Actions() {
		got = append(got, info.Type)
	}
	first := slices.Index(got, setB[0])
	if first < 0 || first+len(setB) > len(got) || !slices.Equal(got[first:first+len(setB)], setB) {
		t.Fatalf("registered: %v\nwant, in a row: %v", got, setB)
	}
	for _, typ := range setB {
		if info, _ := Lookup(typ); info.Help == "" {
			t.Errorf("%s has no help text", typ)
		}
	}
}

// The defaults and the primary attributes are part of the protocol.
func TestSetBDefaultsAndPrimaries(t *testing.T) {
	defaults := map[string]string{
		"case.delimiters": " -_.", "strip.where": "anywhere", "crop.occurrence": "first", "swap.occurrence": "first",
		"truncate.from": "end", "pad.fill": "0", "pad.side": "left", "renumber.occurrence": "first",
		"sanitize.for": "both", "sanitize.with": "_", "transliterate.mode": "diacritics", "unicode_normalize.form": "nfc",
		"reformat_date.from": "YYYY-MM-DD;YYYY.MM.DD;YYYY_MM_DD;YYYYMMDD;DD-MM-YYYY;DD.MM.YYYY",
	}
	primaries := map[string]string{"case": "to", "strip": "class", "swap": "separator", "rearrange": "to", "truncate": "max",
		"pad": "width", "extension": "mode", "transliterate": "mode", "unicode_normalize": "form", "reformat_date": "to"}
	for _, typ := range setB {
		info, ok := Lookup(typ)
		if !ok {
			t.Fatalf("%s is not registered", typ)
		}
		primary := ""
		if f := info.PrimaryField(); f != nil {
			primary = f.Name
		}
		if primary != primaries[typ] {
			t.Errorf("%s: primary is %q, want %q", typ, primary, primaries[typ])
		}
		a := info.New()
		for i := range info.Fields {
			f := &info.Fields[i]
			key := typ + "." + f.Name
			if f.Default != defaults[key] {
				t.Errorf("%s: default is %q, want %q", key, f.Default, defaults[key])
			}
			if !f.IsDefault(a) {
				t.Errorf("%s: a new action does not start at its default", key)
			}
			delete(defaults, key)
		}
	}
	for key := range defaults {
		t.Errorf("%s does not exist", key)
	}
}

func TestCase(t *testing.T) {
	runCases(t, []renameCase{
		{"lower", `  - {type: case, to: lower}`, "Hello WORLD.TXT ÉCOLE", "hello world.TXT école", ""},
		{"upper", `  - {type: case, to: upper}`, "héllo wörld.txt", "HÉLLO WÖRLD.txt", ""},
		{"title", `  - {type: case, to: title}`, "the QUICK brown-fox_jumps.over", "The Quick Brown-Fox_Jumps.over", "|"},
		{"title splits at a dot too", `  - {type: case, to: title, target: full}`, "john.SMITH.txt", "John.Smith.Txt", ""},
		{"title with no delimiters splits at spaces only", `  - {type: case, to: title, delimiters: ""}`, "the-quick brown_fox", "The-quick Brown_fox", "|"},
		{"title with other delimiters", `  - {type: case, to: title, delimiters: "+"}`, "a+b-c d", "A+B-c D", "|"},
		{"title with small words", `  - {type: case, to: title, small_words: "a, an, of, the"}`, "the lord OF the rings", "The Lord of the Rings", "|"},
		{"small words matter in title case only", `  - {type: case, to: first_letter, small_words: "of"}`, "lord of rings", "Lord Of Rings", "|"},
		{"title leaves a letter after a digit", `  - {type: case, to: title}`, "2ND floor (west) 'tis", "2nd Floor (West) 'Tis", "|"},
		{"sentence", `  - {type: case, to: sentence}`, "HELLO wORLD AGAIN", "Hello world again", "|"},
		{"sentence starts at the first letter", `  - {type: case, to: sentence}`, "01 - HELLO World", "01 - Hello world", "|"},
		{"invert", `  - {type: case, to: invert}`, "Hello World Éa", "hELLO wORLD éA", "|"},
		{"first letter", `  - {type: case, to: first_letter}`, "hello wORLD iPad", "Hello WORLD IPad", "|"},
		{"camel", `  - {type: case, to: camel}`, "My file-name_here now", "myFileNameHereNow", "|"},
		{"pascal", `  - {type: case, to: pascal}`, "my file-name_HERE", "MyFileNameHere", "|"},
		{"snake", `  - {type: case, to: snake}`, "MyFileName here", "my_file_name_here", "|"},
		{"kebab", `  - {type: case, to: kebab}`, "myFileName  Here", "my-file-name-here", "|"},
		{"snake splits at a dot too", `  - {type: case, to: snake}`, "My.File.Name.TXT", "my_file_name.TXT", ""},
		{"camel splits only where lower meets upper", `  - {type: case, to: camel}`, "parse HTMLPage v2Final", "parseHtmlpageV2final", "|"},
		{"camel with accents", `  - {type: case, to: snake}`, "ÉcoleÉté", "école_été", ""},
		{"exceptions", `  - {type: case, to: title, exceptions: "CD, iPad"}`, "my IPAD cd-rom cds", "My iPad CD-Rom Cds", "|"},
		{"exceptions in every case", `  - {type: case, to: lower, exceptions: "USB"}`, "My Usb Stick USBX", "my USB stick usbx", "|"},
		{"an exception next to an underscore", `  - {type: case, to: upper, exceptions: "iPad"}`, "my_ipad_2", "MY_iPad_2", ""},
		{"the longer exception wins", `  - {type: case, to: lower, exceptions: "CD, CD-ROM"}`, "A Cd-Rom And A Cd", "a CD-ROM and a CD", "|"},
		{"snake with exceptions", `  - {type: case, to: snake, exceptions: "iPad, CD"}`, "My iPad cd Box", "my_iPad_CD_box", "|"},
		{"pascal with exceptions", `  - {type: case, to: pascal, exceptions: "iPad"}`, "my ipad box", "MyiPadBox", "|"},
		{"title with accents", `  - {type: case, to: title}`, "élan ñandú " + eAcute + "cole ÉTÉ", "Élan Ñandú \u00c9cole Été", "|"},
		{"other scripts", `  - {type: case, to: upper}`, "привет ελλάδα 日本語", "ПРИВЕТ ΕΛΛΆΔΑ 日本語", "|"},
		{"title around emoji and CJK", `  - {type: case, to: title}`, emojiFamily + " great 日本 job", emojiFamily + " Great 日本 Job", "|"},
		{"nothing left", `  - {type: case, to: camel}`, "-_-", "", ""},
	})
}

func TestStrip(t *testing.T) {
	runCases(t, []renameCase{
		{"digits", `  - {type: strip, class: digits}`, "a1b22c.mp3 ٣x", "abc.mp3 x", ""},
		{"letters", `  - {type: strip, class: letters}`, "abc123déf日本", "123", ""},
		{"upper", `  - {type: strip, class: upper}`, "HeLLo Élan", "eo lan", "|"},
		{"lower", `  - {type: strip, class: lower}`, "HeLLo Élan", "HLL É", "|"},
		{"symbols", `  - {type: strip, class: symbols}`, "a-b_c!d(e)+f€", "abcd(e)f", ""},
		{"brackets", `  - {type: strip, class: brackets}`, "a(b)[c]{d}<e>-f", "abcde-f", ""},
		{"spaces", `  - {type: strip, class: spaces}`, "a b\u00a0c\u3000d", "abcd", "|"},
		{"emoji", `  - {type: strip, class: emoji}`,
			"a\U0001F600b" + emojiFamily + "c" + emojiHand + "d" + emojiFlag + "e\u2B50f\u2600\uFE0Fg\u00A9\uFE0Fh" + emojiKeycap + "i", "abcdefghi", ""},
		{"a plain symbol is not an emoji", `  - {type: strip, class: emoji}`, "a©b→c", "a©b→c", ""},
		{"an emoji is not a symbol", `  - {type: strip, class: symbols}`, "a\U0001F600!b" + emojiFamily, "a\U0001F600b" + emojiFamily, ""},
		{"custom", `  - {type: strip, class: custom, chars: "-_"}`, "a-b_c+d", "abc+d", ""},
		{"custom compares whole characters", `  - {type: strip, class: custom, chars: e}`, "\u00e9e" + eAcute, "\u00e9\u00e9", ""},
		{"custom does not care how an accent is stored", `  - {type: strip, class: custom, chars: "\u00e9"}`, eAcute + "x\u00e9", "x", ""},
		{"custom emoji", `  - {type: strip, class: custom, chars: "` + emojiHand + `"}`, "a" + emojiHand + "b\U0001F44D", "ab\U0001F44D", ""},
		{"several classes", `  - {type: strip, class: "digits, spaces"}`, "a 1 b 2", "ab", "|"},
		{"leading", `  - {type: strip, class: digits, where: leading}`, "123abc456", "abc456", ""},
		{"trailing", `  - {type: strip, class: digits, where: trailing}`, "123abc456", "123abc", ""},
		{"leading, of several classes", `  - {type: strip, class: "digits,symbols,spaces", where: leading}`, "01 - Song 2", "Song 2", "|"},
		{"trailing emoji", `  - {type: strip, class: emoji, where: trailing}`, emojiHand + "a" + emojiHand + emojiFamily, emojiHand + "a", ""},
		{"keep only", `  - {type: strip, class: "letters,digits", keep_only: true}`, "a-b 1!é", "ab1é", "|"},
		{"keep only, at the end", `  - {type: strip, class: letters, keep_only: true, where: trailing}`, "1abc23!", "1abc", ""},
		{"keep only custom", `  - {type: strip, class: custom, chars: abc, keep_only: true}`, "aXbYcZ", "abc", ""},
		{"nothing left", `  - {type: strip, class: digits}`, "123", "", ""},
		{"nothing to remove", `  - {type: strip, class: emoji}`, "abc 日本", "abc 日本", "|"},
	})
}

func TestClean(t *testing.T) {
	runCases(t, []renameCase{
		{"trims and collapses when nothing is set", `  - {type: clean}`, "  my   file  .txt", "my file.txt", "|"},
		{"trim only", `  - {type: clean, trim: true}`, "  a   b  ", "a   b", "|"},
		{"collapse only", `  - {type: clean, collapse_spaces: true}`, "  a   b  ", " a b ", "|"},
		{"collapse keeps the first space of a row", `  - {type: clean, collapse_spaces: true}`, "a\u3000\u3000 b", "a\u3000b", "|"},
		{"separators to spaces", `  - {type: clean, separators_to_spaces: true}`, "my_file.name.v1.2_final.txt", "my file name v1.2 final.txt", "|"},
		{"a dot needs a digit on both sides to stay", `  - {type: clean, separators_to_spaces: true}`, "s01.e02.1.txt", "s01 e02.1.txt", "|"},
		{"split camel case", `  - {type: clean, split_camel_case: true}`, "MyFileName myXMLFile ÉcoleÉté", "My File Name my XMLFile École Été", "|"},
		{"remove bracketed", `  - {type: clean, remove_bracketed: true}`, "Song (Live) [2010] {x}.mp3", "Song   .mp3", "|"},
		{"remove brackets inside brackets", `  - {type: clean, remove_bracketed: true}`, "a (b [c] (d) e) f", "a  f", "|"},
		{"a bracket without its pair stays", `  - {type: clean, remove_bracketed: true}`, "a (b] c) d [e", "a  d [e", "|"},
		{"duplicate words", `  - {type: clean, duplicate_words: true}`, "the The THE cat cat sat sat.", "the cat sat sat.", "|"},
		{"one option switches the usual two off", `  - {type: clean, duplicate_words: true}`, " a  a ", " a ", "|"},
		{"separators go before duplicate words", `  - {type: clean, separators_to_spaces: true, duplicate_words: true}`, "a_A_b", "a b", "|"},
		{"brackets go before duplicate words", `  - {type: clean, remove_bracketed: true, duplicate_words: true, collapse_spaces: true}`, "x (y) x", "x", "|"},
		{"everything at once", `  - {type: clean, trim: true, collapse_spaces: true, separators_to_spaces: true, split_camel_case: true, remove_bracketed: true, duplicate_words: true}`,
			" My_my.FileName (copy)  [1].txt", "My File Name.txt", "|"},
		{"nothing left", `  - {type: clean, remove_bracketed: true, trim: true}`, " (a) ", "", "|"},
	})
}

func TestCrop(t *testing.T) {
	runCases(t, []renameCase{
		{"before", `  - {type: crop, before: " - "}`, "Artist - Title - Live.mp3", "Title - Live.mp3", "|"},
		{"before, keeping the marker", `  - {type: crop, before: IMG, keep_marker: true}`, "xx_IMG_1", "IMG_1", ""},
		{"after", `  - {type: crop, after: " - "}`, "Artist - Title - Live.mp3", "Artist.mp3", "|"},
		{"after, keeping the marker", `  - {type: crop, after: ")", keep_marker: true}`, "a (b) c (d)", "a (b)", "|"},
		{"before the last", `  - {type: crop, before: " - ", occurrence: last}`, "Artist - Title - Live", "Live", "|"},
		{"after the last", `  - {type: crop, after: " - ", occurrence: last}`, "Artist - Title - Live", "Artist - Title", "|"},
		{"after the second", `  - {type: crop, after: "-", occurrence: 2}`, "a-b-c-d", "a-b", ""},
		{"before the second from the end", `  - {type: crop, before: "-", occurrence: -2}`, "a-b-c-d", "c-d", ""},
		{"an occurrence that is not there", `  - {type: crop, after: "-", occurrence: 5}`, "a-b-c", "a-b-c", ""},
		{"between two markers", `  - {type: crop, before: "(", after: ")"}`, "x (keep) y (z)", "keep", "|"},
		{"between two markers, keeping them", `  - {type: crop, before: "[", after: "]", keep_marker: true}`, "x [keep] y", "[keep]", "|"},
		{"the second marker is looked for after the first", `  - {type: crop, before: "(", after: ")"}`, "a) b (c) d", "c", "|"},
		{"one of two markers is missing", `  - {type: crop, before: "(", after: ")"}`, "x (keep y|x keep) y", "keep y|x keep", "|"},
		{"marker not found", `  - {type: crop, before: "#"}`, "abc", "abc", ""},
		{"case matters", `  - {type: crop, before: img_}`, "IMG_1", "IMG_1", ""},
		{"ignore case", `  - {type: crop, before: img_, ignore_case: true}`, "IMG_1", "1", ""},
		{"a token in the marker", `  - {type: crop, before: "{ext}_"}`, "old_jpg_photo.jpg", "photo.jpg", ""},
		{"a marker that is empty for the file", `  - {type: crop, after: "{ext}"}`, "abc", "abc", ""},
		{"an accented marker", `  - {type: crop, before: é}`, "caféteria", "teria", ""},
		{"an emoji marker", `  - {type: crop, after: "` + emojiHand + `", keep_marker: true}`, "ok" + emojiHand + "done" + emojiHand, "ok" + emojiHand, ""},
		{"nothing left", `  - {type: crop, after: a}`, "abc", "", ""},
	})
}

func TestMovePart(t *testing.T) {
	runCases(t, []renameCase{
		{"a text, to the start", `  - {type: move_part, find: "2024"}`, "IMG_2024_x", "2024IMG__x", ""},
		{"a text, to the end", `  - {type: move_part, find: "2024_", to: end}`, "2024_report.pdf", "report2024_.pdf", ""},
		{"a text, to a position", `  - {type: move_part, find: X, to: 2}`, "Xabcd", "abXcd", ""},
		{"the position is counted without the part", `  - {type: move_part, find: X, to: 3}`, "aXbcd", "abcXd", ""},
		{"a position from the end", `  - {type: move_part, find: X, to: -1}`, "Xabcd", "abcXd", ""},
		{"only the first match moves", `  - {type: move_part, find: ab, to: end}`, "ab-ab-c", "-ab-cab", ""},
		{"characters from the start", `  - {type: move_part, count: 3, to: end}`, "abcdef.txt", "defabc.txt", ""},
		{"characters from a position", `  - {type: move_part, count: 2, at: 1, to: end}`, "abcdef", "adefbc", ""},
		{"characters from the end", `  - {type: move_part, count: 4, at: -4}`, "report2024", "2024report", ""},
		{"more characters than there are", `  - {type: move_part, count: 9, at: 4}`, "abcdef", "efabcd", ""},
		{"no characters at the end", `  - {type: move_part, count: 2, at: end, to: 1}`, "abc", "abc", ""},
		{"before a text", `  - {type: move_part, find: "2024", before: IMG}`, "x_IMG_2024", "x_2024IMG_", ""},
		{"after a text", `  - {type: move_part, count: 1, after: "-"}`, "Xa-b-c", "a-Xb-c", ""},
		{"the part is not found", `  - {type: move_part, find: "#", to: end}`, "abc", "abc", ""},
		{"the place is not found", `  - {type: move_part, find: a, before: "#"}`, "abc", "abc", ""},
		{"the place is looked for without the part", `  - {type: move_part, find: ab, after: a}`, "abc|abca", "abc|caab", "|"},
		{"visible characters", `  - {type: move_part, count: 1, to: end}`, emojiFamily + "ab|" + eAcute + "ab|日本語", "ab" + emojiFamily + "|ab" + eAcute + "|本語日", "|"},
		{"visible characters at the new place", `  - {type: move_part, find: X, to: 1}`, "X" + eAcute + "a|X" + emojiHand + "a", eAcute + "Xa|" + emojiHand + "Xa", "|"},
		{"a token in the part", `  - {type: move_part, find: "{ext}", to: end}`, "txt-a.txt|a", "-atxt.txt|a", "|"},
	})
}

func TestSwap(t *testing.T) {
	runCases(t, []renameCase{
		{"swap", `  - {type: swap, separator: " - "}`, "Artist - Title.mp3", "Title - Artist.mp3", "|"},
		{"around the first by default", `  - {type: swap, separator: " - "}`, "A - B - C", "B - C - A", "|"},
		{"around the last", `  - {type: swap, separator: " - ", occurrence: last}`, "A - B - C", "C - A - B", "|"},
		{"around the second", `  - {type: swap, separator: "-", occurrence: 2}`, "a-b-c-d", "c-d-a-b", ""},
		{"all turns the parts around", `  - {type: swap, separator: "-", occurrence: all}`, "a-b-c-d", "d-c-b-a", ""},
		{"separator not found", `  - {type: swap, separator: "+"}`, "a-b", "a-b", ""},
		{"an occurrence that is not there", `  - {type: swap, separator: "-", occurrence: 3}`, "a-b-c", "a-b-c", ""},
		{"an empty side", `  - {type: swap, separator: "-"}`, "-a|a-", "a-|-a", "|"},
		{"a token in the separator", `  - {type: swap, separator: "_{counter}_"}`, "a_1_b a_1_b", "b_1_a a_1_b", ""},
		{"a wide separator", `  - {type: swap, separator: "・"}`, "姓・名", "名・姓", ""},
		{"an emoji separator", `  - {type: swap, separator: "` + emojiFamily + `"}`, "é" + emojiFamily + "日本", "日本" + emojiFamily + "é", ""},
	})
}

func TestRearrange(t *testing.T) {
	runCases(t, []renameCase{
		{"two parts", `  - {type: rearrange, to: "$2 - $1", split: " - "}`, "Artist - Title.mp3", "Title - Artist.mp3", "|"},
		{"three parts", `  - {type: rearrange, to: "$3_$1_$2", split: "_"}`, "a_b_c", "c_a_b", ""},
		{"counted from the end", `  - {type: rearrange, to: "$-1.$-2.$1", split: "-"}`, "a-b-c-d", "d.c.a", ""},
		{"the whole text", `  - {type: rearrange, to: "[$0] $2", split: "-"}`, "a-b", "[a-b] b", "|"},
		{"a missing part is empty", `  - {type: rearrange, to: "$1+$3+$-3+", split: "-"}`, "a-b", "a+++", ""},
		{"a literal dollar", `  - {type: rearrange, to: "$$$2", split: "-"}`, "a-b", "$b", ""},
		{"the separator is not a pattern", `  - {type: rearrange, to: "$2+$1", split: "+"}`, "a+b|aab", "b+a|aab", "|"},
		{"pattern", `  - {type: rearrange, to: "$2$1", pattern: '\s*[-_]\s*'}`, "a - b|c_d", "ba|dc", "|"},
		{"a pattern between two characters", `  - {type: rearrange, to: "$1 $2 $3", pattern: '(?=[A-Z])'}`, "MyFileName", "My File Name", "|"},
		{"separator not found", `  - {type: rearrange, to: X, split: "#"}`, "abc", "abc", ""},
		{"pattern not found", `  - {type: rearrange, to: X, pattern: '\d'}`, "abc", "abc", ""},
		{"tokens", `  - {type: rearrange, to: "{counter:2} $2 $1", split: " "}`, "a b|c d", "01 b a|02 d c", "|"},
		{"a token in the separator", `  - {type: rearrange, to: "$2$1", split: "{ext}"}`, "a-txt-b.txt|a-txt-b", "-ba-.txt|a-txt-b", "|"},
		{"a wide separator", `  - {type: rearrange, to: "$2・$1", split: "・"}`, "姓・名", "名・姓", ""},
		{"nothing left", `  - {type: rearrange, to: "$3", split: "-"}`, "a-b", "", ""},
	})
}

func TestTruncate(t *testing.T) {
	runCases(t, []renameCase{
		{"truncate", `  - {type: truncate, max: 3}`, "abcdef.txt ab abc abcd", "abc.txt ab abc abc", ""},
		{"from the start", `  - {type: truncate, max: 3, from: start}`, "abcdef.txt abc", "def.txt abc", ""},
		{"one", `  - {type: truncate, max: 1}`, "abc", "a", ""},
		{"visible characters", `  - {type: truncate, max: 2}`, emojiFamily + eAcute + "x|日本語|" + emojiHand + emojiHand + emojiHand, emojiFamily + eAcute + "|日本|" + emojiHand + emojiHand, "|"},
		{"visible characters from the start", `  - {type: truncate, max: 2, from: start}`, "x" + eAcute + emojiFamily + "|日本語", eAcute + emojiFamily + "|本語", "|"},
		{"the extension", `  - {type: truncate, max: 3, target: extension}`, "a.jpeg", "a.jpe", ""},
	})
}

func TestPad(t *testing.T) {
	runCases(t, []renameCase{
		{"pad", `  - {type: pad, width: 3}`, "7.txt 42 123 1234", "007.txt 042 123 1234", ""},
		{"on the right", `  - {type: pad, width: 5, fill: "-", side: right}`, "ab", "ab---", ""},
		{"with spaces", `  - {type: pad, width: 4, fill: " "}`, "ab", "  ab", "|"},
		{"visible characters", `  - {type: pad, width: 3, fill: "·"}`, eAcute + "|" + emojiHand + "x|日本語", "··" + eAcute + "|·" + emojiHand + "x|日本語", "|"},
		{"an emoji to fill with", `  - {type: pad, width: 3, fill: "` + emojiHand + `", side: right}`, "a", "a" + emojiHand + emojiHand, ""},
		{"every number", `  - {type: pad, width: 3, within: '\d+'}`, "ep1-part22", "ep001-part022", ""},
	})
}

func TestRenumber(t *testing.T) {
	runCases(t, []renameCase{
		{"add", `  - {type: renumber, add: 1}`, "IMG_009.jpg file99 v1.mp3", "IMG_010.jpg file100 v2.mp3", ""},
		{"take away, never below zero", `  - {type: renumber, add: -5}`, "file10 file3 file05", "file05 file0 file00", ""},
		{"the first number by default", `  - {type: renumber, add: 1}`, "s01e02", "s02e02", ""},
		{"the last number", `  - {type: renumber, add: 1, occurrence: last}`, "s01e02", "s01e03", ""},
		{"the second number", `  - {type: renumber, add: 1, occurrence: 2}`, "a1b2c3", "a1b3c3", ""},
		{"every number", `  - {type: renumber, add: 1, occurrence: all}`, "s01e09", "s02e10", ""},
		{"an occurrence that is not there", `  - {type: renumber, add: 1, occurrence: 3}`, "a1b2", "a1b2", ""},
		{"set", `  - {type: renumber, set: 7}`, "IMG_0042 a5", "IMG_7 a7", ""},
		{"set keeps the zeros it is written with", `  - {type: renumber, set: "007"}`, "IMG_42 a12345", "IMG_007 a007", ""},
		{"set with a width", `  - {type: renumber, set: "007", width: 2}`, "a1", "a07", ""},
		{"set to zero", `  - {type: renumber, set: 0}`, "a15", "a0", ""},
		{"set, then add", `  - {type: renumber, set: "10", add: 5}`, "a1", "a15", ""},
		{"width", `  - {type: renumber, width: 3}`, "a7 a0007 a12345 a007", "a007 a007 a12345 a007", ""},
		{"add with a width", `  - {type: renumber, add: 1, width: 4}`, "a9", "a0010", ""},
		{"no number", `  - {type: renumber, add: 1}`, "abc", "abc", ""},
		{"a very long number", `  - {type: renumber, add: 1}`, "99999999999999999999999", "100000000000000000000000", ""},
		{"only the digits 0 to 9", `  - {type: renumber, add: 1}`, "a٣b", "a٣b", ""},
	})
}

func TestReplaceList(t *testing.T) {
	runCases(t, []renameCase{
		{"a swap", `  - {type: replace_list, pairs: [[a, b], [b, a]]}`, "abba.txt", "baab.txt", ""},
		{"pairs written as a mapping", `  - {type: replace_list, pairs: {a: b, b: a}}`, "abba", "baab", ""},
		{"the first pair that fits wins", `  - {type: replace_list, pairs: [[ab, X], [a, Y], [abc, Z]]}`, "abc-a", "Xc-Y", ""},
		{"a result is not replaced again", `  - {type: replace_list, pairs: [[a, aa], [aa, b]]}`, "aa", "aaaa", ""},
		{"case matters", `  - {type: replace_list, pairs: [[img, Photo]]}`, "IMG_img", "IMG_Photo", ""},
		{"ignore case", `  - {type: replace_list, pairs: [[img, Photo]], ignore_case: true}`, "IMG_Img", "Photo_Photo", ""},
		{"whole words", `  - {type: replace_list, pairs: [[cat, dog], [a, the]], whole_words: true}`, "cat concat a cat_x", "dog concat the cat_x", "|"},
		{"whole words can pick a later pair", `  - {type: replace_list, pairs: [[ab, X], [abc, Y]], whole_words: true}`, "abc ab", "Y X", "|"},
		{"remove", `  - {type: replace_list, pairs: [[a, ""], [" ", _]]}`, "b a n a", "b__n_", "|"},
		{"special characters are not a pattern", `  - {type: replace_list, pairs: [["a.c", X], ["(1)", "[1]"], ["$", S]], target: full}`, "abc a.c (1) $", "abc X [1] S", "|"},
		{"tokens on both sides", `  - {type: replace_list, pairs: [["{ext}", E], [x, "{counter}"]]}`, "txt-x.txt y-x", "E-1.txt y-2", ""},
		{"other scripts", `  - {type: replace_list, pairs: [[é, e], [日本, JP], ["` + emojiHand + `", ok]]}`, "café日本" + emojiHand, "cafeJPok", ""},
		{"nothing found", `  - {type: replace_list, pairs: [[x, y]]}`, "abc", "abc", ""},
	})
}

func TestExtension(t *testing.T) {
	runCases(t, []renameCase{
		{"lower", `  - {type: extension, mode: lower}`, "A.JPG b.Txt c", "A.jpg b.txt c", ""},
		{"upper", `  - {type: extension, mode: upper}`, "a.jpg b.é", "a.JPG b.É", ""},
		{"set", `  - {type: extension, mode: set, text: png}`, "a.jpg b a.tar.gz", "a.png b.png a.tar.png", ""},
		{"set, written with its dot", `  - {type: extension, mode: set, text: ".tar.gz"}`, "a.zip", "a.tar.gz", ""},
		{"append", `  - {type: extension, mode: append, text: bak}`, "a.txt b", "a.txt.bak b.bak", ""},
		{"append, written with its dot", `  - {type: extension, mode: append, text: ".bak"}`, "a.txt", "a.txt.bak", ""},
		{"remove", `  - {type: extension, mode: remove}`, "a.txt a.tar.gz b .hidden", "a a.tar b .hidden", ""},
		{"dedupe", `  - {type: extension, mode: dedupe}`, "a.jpg.JPG b.JPG.jpg.jpg c.jpg d.tar.gz e", "a.jpg b.JPG c.jpg d.tar.gz e", ""},
		{"folders are left alone", `  - {type: extension, mode: upper}`, "v1.2/ a.b", "v1.2 a.B", ""},
		{"folders get no extension", `  - {type: extension, mode: set, text: txt}`, "photos.old/ notes/", "photos.old notes", ""},
		{"folders lose nothing", `  - {type: extension, mode: remove}`, "photos.old/", "photos.old", ""},
		{"the whole name whatever the target", `  - {type: extension, mode: upper, target: name}`, "a.jpg", "a.JPG", ""},
		{"tokens", `  - {type: extension, mode: set, text: "{counter:2}"}`, "a.x b.x", "a.01 b.02", ""},
		{"a text that is empty for the file", `  - {type: extension, mode: append, text: "{ext}"}`, "a.txt b", "a.txt.txt b", ""},
	})
}

func TestSanitize(t *testing.T) {
	runCases(t, []renameCase{
		{"both systems by default", `  - {type: sanitize}`, `a<b>c:d"e/f\g|h?i*j.txt`, "a_b_c_d_e_f_g_h_i_j.txt", ";"},
		{"control characters", `  - {type: sanitize}`, "a\tb\x01c", "a_b_c", ";"},
		{"dots and spaces at the end", `  - {type: sanitize}`, "name. . ;a.txt.;b ;.a.", "name;a.txt;b;.a", ";"},
		{"reserved names", `  - {type: sanitize}`, "CON.txt;con;NUL.tar.gz;COM1;LPT9.x;CON .txt;console.txt;COM0;lpt²;conin$.log", "CON_.txt;con_;NUL_.tar.gz;COM1_;LPT9_.x;CON _.txt;console.txt;COM0_;lpt²_;conin$_.log", ";"},
		{"reserved once its end is trimmed", `  - {type: sanitize}`, "aux.;PRN ", "aux_;PRN_", ";"},
		{"another replacement", `  - {type: sanitize, with: "-"}`, "a:b?.txt;CON", "a-b-.txt;CON-", ";"},
		{"a longer replacement", `  - {type: sanitize, with: "[x]"}`, "a?b", "a[x]b", ";"},
		{"no replacement", `  - {type: sanitize, with: ""}`, "a:b?.txt;CON.txt;???;:.txt;aux.", "ab.txt;CON_.txt;_;_.txt;aux_", ";"},
		{"nothing left", `  - {type: sanitize}`, ". .", "_", ";"},
		{"macos", `  - {type: sanitize, for: macos}`, "a:b/c?d*. ;CON.txt", "a_b_c?d*. ;CON.txt", ";"},
		{"windows", `  - {type: sanitize, for: windows}`, "a:b/c?d*. ;CON.txt", "a_b_c_d_;CON_.txt", ";"},
		{"other scripts are fine", `  - {type: sanitize}`, "日本語 " + emojiFamily + " é.txt", "日本語 " + emojiFamily + " é.txt", ";"},
		{"the whole name whatever the target", `  - {type: sanitize, target: extension}`, "a?.t:t", "a_.t_t", ";"},
	})
}

func TestTransliterate(t *testing.T) {
	runCases(t, []renameCase{
		{"accents", `  - {type: transliterate}`, "Crème Brûlée Ångström Señor.txt", "Creme Brulee Angstrom Senor.txt", "|"},
		{"the mode by name", `  - {type: transliterate, mode: diacritics}`, "Việt Nam", "Viet Nam", "|"},
		{"letters that do not come apart", `  - {type: transliterate}`, "ßæÆøØđĐłŁœŒþÞðÐı", "ssaeAEoOdDlLoeOEthThdDi", ""},
		{"words", `  - {type: transliterate}`, "Straße Łódź Þór Æther œuvre", "Strasse Lodz Thor AEther oeuvre", "|"},
		{"an accent stored on its own", `  - {type: transliterate}`, "caf" + eAcute + " n\u0303", "cafe n", "|"},
		{"several accents on one letter", `  - {type: transliterate}`, "ǿ ệ", "o e", "|"},
		{"Greek", `  - {type: transliterate}`, "Ελλάδα", "Ελλαδα", ""},
		{"other scripts keep their marks", `  - {type: transliterate}`, "ガイド パパ|Чайка ёж|한글|हिन्दी", "ガイド パパ|Чайка ёж|한글|हिन्दी", "|"},
		{"emoji stay whole", `  - {type: transliterate}`, emojiKeycap + " " + emojiFamily + " é", emojiKeycap + " " + emojiFamily + " e", "|"},
		{"nothing to do", `  - {type: transliterate}`, "plain.txt", "plain.txt", ""},
	})
}

func TestUnicodeNormalize(t *testing.T) {
	runCases(t, []renameCase{
		{"nfc by default", `  - {type: unicode_normalize}`, "caf" + eAcute + ".txt", "caf\u00e9.txt", ""},
		{"nfc", `  - {type: unicode_normalize, form: nfc}`, "\u1112\u1161\u11ab " + eAcute + " か\u3099", "\ud55c \u00e9 が", "|"},
		{"nfd", `  - {type: unicode_normalize, form: nfd}`, "caf\u00e9 \ud55c が", "caf" + eAcute + " \u1112\u1161\u11ab か\u3099", "|"},
		{"nfkc", `  - {type: unicode_normalize, form: nfkc}`, "ﬁ①Ａｂ " + eAcute, "fi1Ab \u00e9", "|"},
		{"nfkd", `  - {type: unicode_normalize, form: nfkd}`, "ﬁ\u00e9", "fi" + eAcute, ""},
		{"nfc keeps look-alikes", `  - {type: unicode_normalize}`, "ﬁ①Ａ", "ﬁ①Ａ", ""},
		{"already in the form", `  - {type: unicode_normalize}`, "plain 日本語 " + emojiFamily, "plain 日本語 " + emojiFamily, "|"},
	})
}

func TestDecode(t *testing.T) {
	runCases(t, []renameCase{
		{"decode", `  - {type: decode}`, "My%20File%20%C3%A9.txt", "My File é.txt", "|"},
		{"codes in lower case", `  - {type: decode}`, "%c3%a9%2d", "é-", "|"},
		{"other scripts", `  - {type: decode}`, "%E6%97%A5%E6%9C%AC %F0%9F%91%8D", "日本 \U0001F44D", "|"},
		{"what is not a code stays", `  - {type: decode}`, "100% %zz %2 %G1 50%", "100% %zz %2 %G1 50%", "|"},
		{"what is not text stays", `  - {type: decode}`, "%FF %C3%28 %E2%82 %41%FF%42 %C3", "%FF %C3( %E2%82 A%FFB %C3", "|"},
		{"a plus is not a space", `  - {type: decode}`, "a+b%2Bc", "a+b+c", "|"},
		{"one level only", `  - {type: decode}`, "%2520", "%20", "|"},
		{"nothing to decode", `  - {type: decode}`, "plain é.txt", "plain é.txt", "|"},
	})
}

func TestReformatDate(t *testing.T) {
	runCases(t, []renameCase{
		{"reformat", `  - {type: reformat_date, to: DD.MM.YYYY}`, "report 2026-03-05.txt", "report 05.03.2026.txt", "|"},
		{"the formats tried by default", `  - {type: reformat_date, to: YYYY-MM-DD}`,
			"a 2026.03.05.txt|2026_03_05 b|IMG_20260305_1|05-03-2026|x 05.03.2026.txt",
			"a 2026-03-05.txt|2026-03-05 b|IMG_2026-03-05_1|2026-03-05|x 2026-03-05.txt", "|"},
		{"the first format that finds a date wins", `  - {type: reformat_date, to: YYYYMMDD}`, "05-03-2026 2026_12_31", "05-03-2026 20261231", "|"},
		{"what only looks like a date is skipped", `  - {type: reformat_date, to: YYYYMMDD}`, "2026-13-45 2026-02-30 2026-02-28", "2026-13-45 2026-02-30 20260228", "|"},
		{"only the first date", `  - {type: reformat_date, to: YYYYMMDD}`, "2026-01-02 2026-03-04", "20260102 2026-03-04", "|"},
		{"no date", `  - {type: reformat_date, to: YYYYMMDD}`, "holiday 1234", "holiday 1234", "|"},
		{"my own format", `  - {type: reformat_date, from: "D MMMM YYYY", to: YYYY-MM-DD}`, "5 December 2026 notes", "2026-12-05 notes", "|"},
		{"my own formats, in order", `  - {type: reformat_date, from: "DD-MM-YYYY; MM-DD-YYYY", to: YYYY-MM-DD}`, "13-01-2026|01-13-2026|02-03-2026", "2026-01-13|2026-01-13|2026-03-02", "|"},
		{"my own format replaces the usual ones", `  - {type: reformat_date, from: DD-MM-YYYY, to: YYYYMMDD}`, "2026-03-05", "2026-03-05", ""},
		{"month names", `  - {type: reformat_date, to: "D MMM YYYY"}`, "2026-03-05", "5 Mar 2026", "|"},
		{"shift", `  - {type: reformat_date, to: YYYY-MM-DD, shift: "+1d"}`, "2026-12-31 2024-02-28", "2027-01-01 2024-02-29", ""},
		{"shift back", `  - {type: reformat_date, to: YYYY-MM-DD, shift: "-1mo -1d"}`, "2026-03-01", "2026-01-31", ""},
		{"a time", `  - {type: reformat_date, from: YYYYMMDD_hhmmss, to: "YYYY-MM-DD hh.mm", shift: "+2h"}`, "IMG_20261231_230500", "IMG_2027-01-01 01.05", "|"},
		{"next to other scripts", `  - {type: reformat_date, to: DD.MM.YYYY}`, "日本 2026-03-05 é" + emojiHand, "日本 05.03.2026 é" + emojiHand, "|"},
	})
}

func TestSetBValidation(t *testing.T) {
	cases := []struct{ name, chain, want string }{
		{"case needs to", `  - {type: case}`, "field.required@/actions/0/to"},
		{"case to", `  - {type: case, to: shout}`, "field.enum@/actions/0/to"},
		{"strip needs class", `  - {type: strip}`, "field.required@/actions/0/class"},
		{"strip class with no word", `  - {type: strip, class: " , "}`, "field.required@/actions/0/class"},
		{"strip class with a word that is not one", `  - {type: strip, class: "digits, vowels"}`, "field.enum@/actions/0/class"},
		{"strip custom needs chars", `  - {type: strip, class: "digits,custom"}`, "field.required@/actions/0/chars"},
		{"strip where", `  - {type: strip, class: digits, where: middle}`, "field.enum@/actions/0/where"},
		{"crop needs a marker", `  - {type: crop, keep_marker: true}`, "field.required@/actions/0/before"},
		{"crop cuts in one place", `  - {type: crop, after: x, occurrence: all}`, "field.range@/actions/0/occurrence"},
		{"crop tokens", `  - {type: crop, before: "{nope}", after: "a{name"}`, "token.unknown@/actions/0/before token.syntax@/actions/0/after"},
		{"move_part needs a part", `  - {type: move_part, to: end}`, "field.required@/actions/0/find"},
		{"move_part at needs count", `  - {type: move_part, at: 2}`, "field.required@/actions/0/find"},
		{"move_part two parts", `  - {type: move_part, find: a, count: 2}`, "field.conflict@/actions/0/find"},
		{"move_part find with at", `  - {type: move_part, find: a, at: 2}`, "field.conflict@/actions/0/find"},
		{"move_part two places", `  - {type: move_part, find: a, to: end, before: b}`, "field.conflict@/actions/0/to"},
		{"move_part before and after", `  - {type: move_part, count: 1, before: a, after: b}`, "field.conflict@/actions/0/to"},
		{"move_part count", `  - {type: move_part, count: -1}`, "field.range@/actions/0/count"},
		{"move_part tokens", `  - {type: move_part, find: "{nope}", after: "{nope}"}`, "token.unknown@/actions/0/find token.unknown@/actions/0/after"},
		{"swap needs a separator", `  - {type: swap}`, "field.required@/actions/0/separator"},
		{"swap token", `  - {type: swap, separator: "{counter:x}"}`, "token.option@/actions/0/separator"},
		{"rearrange needs to", `  - {type: rearrange, split: "-"}`, "field.required@/actions/0/to"},
		{"rearrange needs a separator", `  - {type: rearrange, to: "$1"}`, "field.required@/actions/0/split"},
		{"rearrange two separators", `  - {type: rearrange, to: "$1", split: "-", pattern: "-"}`, "field.conflict@/actions/0/split"},
		{"rearrange pattern", `  - {type: rearrange, to: "$1", pattern: "("}`, "regex.invalid@/actions/0/pattern"},
		{"rearrange tokens", `  - {type: rearrange, to: "{nope}", split: "{nope}"}`, "token.unknown@/actions/0/to token.unknown@/actions/0/split"},
		{"rearrange part by name", `  - {type: rearrange, to: "${x}", split: "-"}`, "token.syntax@/actions/0/to"},
		{"truncate needs max", `  - {type: truncate}`, "field.range@/actions/0/max"},
		{"truncate from", `  - {type: truncate, max: 3, from: middle}`, "field.enum@/actions/0/from"},
		{"pad needs width", `  - {type: pad}`, "field.range@/actions/0/width"},
		{"pad width beyond any name", `  - {type: pad, width: 256}`, "field.range@/actions/0/width"},
		{"pad fill of two characters", `  - {type: pad, width: 3, fill: ab}`, "field.range@/actions/0/fill"},
		{"pad fill of none", `  - {type: pad, width: 3, fill: ""}`, "field.range@/actions/0/fill"},
		{"pad side", `  - {type: pad, width: 3, side: middle}`, "field.enum@/actions/0/side"},
		{"renumber needs a change", `  - {type: renumber, occurrence: last}`, "field.required@/actions/0/add"},
		{"renumber set to a word", `  - {type: renumber, set: x}`, "field.type@/actions/0/set"},
		{"renumber set below zero", `  - {type: renumber, set: -1}`, "field.type@/actions/0/set"},
		{"renumber set to a fraction", `  - {type: renumber, set: 1.5}`, "field.type@/actions/0/set"},
		{"renumber width", `  - {type: renumber, width: -1}`, "field.range@/actions/0/width"},
		{"replace_list needs pairs", `  - {type: replace_list, ignore_case: true}`, "field.required@/actions/0/pairs"},
		{"replace_list with an empty list", `  - {type: replace_list, pairs: []}`, "field.required@/actions/0/pairs"},
		{"replace_list pairs", `  - {type: replace_list, pairs: [[a, b], ["{nope}", c], [d, "a}"], ["", e]]}`,
			"token.unknown@/actions/0/pairs/1 token.syntax@/actions/0/pairs/2 field.required@/actions/0/pairs/3"},
		{"extension needs mode", `  - {type: extension}`, "field.required@/actions/0/mode"},
		{"extension mode", `  - {type: extension, mode: swap}`, "field.enum@/actions/0/mode"},
		{"extension set needs text", `  - {type: extension, mode: set}`, "field.required@/actions/0/text"},
		{"extension append needs more than a dot", `  - {type: extension, mode: append, text: "."}`, "field.required@/actions/0/text"},
		{"extension token", `  - {type: extension, mode: set, text: "{nope}"}`, "token.unknown@/actions/0/text"},
		{"sanitize for", `  - {type: sanitize, for: linux}`, "field.enum@/actions/0/for"},
		{"sanitize with", `  - {type: sanitize, with: "a?"}`, "field.range@/actions/0/with"},
		{"sanitize with, on macos", `  - {type: sanitize, for: macos, with: "/"}`, "field.range@/actions/0/with"},
		{"transliterate mode", `  - {type: transliterate, mode: pinyin}`, "field.enum@/actions/0/mode"},
		{"unicode_normalize form", `  - {type: unicode_normalize, form: nfx}`, "field.enum@/actions/0/form"},
		{"reformat_date needs to", `  - {type: reformat_date}`, "field.required@/actions/0/to"},
		{"reformat_date to", `  - {type: reformat_date, to: "DD DD"}`, "date.format@/actions/0/to"},
		{"reformat_date to without a date", `  - {type: reformat_date, to: hello}`, "date.format@/actions/0/to"},
		{"reformat_date from", `  - {type: reformat_date, to: YYYY, from: "YYYY-MM-DD;nope;YYYY YYYY"}`, "date.format@/actions/0/from date.format@/actions/0/from"},
		{"reformat_date from with no format", `  - {type: reformat_date, to: YYYY, from: " ; "}`, "date.format@/actions/0/from"},
		{"reformat_date shift", `  - {type: reformat_date, to: YYYY, shift: tomorrow}`, "date.shift@/actions/0/shift"},
		{"what is allowed", "  - {type: sanitize, for: macos, with: \"?\"}\n  - {type: sanitize, with: \"\"}\n  - {type: crop, after: x, occurrence: -2}\n" +
			"  - {type: renumber, set: 0}\n  - {type: extension, mode: remove, text: \"\"}\n  - {type: move_part, count: 1}\n  - {type: decode}\n  - {type: clean}", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ps := Validate(mustLoad(t, actions(c.chain)))
			if got := codes(ps); got != c.want {
				t.Errorf("got  %s\nwant %s\n%v", got, c.want, ps)
			}
			for _, p := range ps {
				if p.Message == "" || p.Severity != SeverityError || p.File != -1 {
					t.Errorf("incomplete problem: %+v", p)
				}
			}
		})
	}
}

// The flags of set B, including an action with no value of its own and a
// list of pairs.
func TestSetBFromArgs(t *testing.T) {
	args := []string{"--decode", "--clean", "--separators-to-spaces", "--case", "title", "--small-words", "of, the",
		"--renumber", "--add", "-1", "--width", "2", "--replace-list", "--pair", " ", "_", "--pair", "_", " ", "--extension", "lower"}
	p, _, ps := FromArgs(args)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if got := ToArgs(p); !slices.Equal(got, args) {
		t.Errorf("written back as %q", got)
	}
	if got := renameAll(t, save(t, p, YAML), "the_lord%20OF_the.rings_10.TXT"); got[0] != "The_Lord_of_the_Rings_09.txt" {
		t.Errorf("got %q", got[0])
	}
}

// Whatever its attributes and whatever the name, an action must not panic,
// and it must not break a name that was valid text.
func TestSetBSurvivesAwkwardInput(t *testing.T) {
	names := []string{"", " ", ".", "a", "a.b", ".hidden", "a.", "old.d/", "IMG_0042 (copy) [2].JPG", "日本語.txt", eAcute + "\u0301",
		emojiFamily + emojiHand + emojiFlag + emojiKeycap, "ab-ab-ab-ab-ab-ab", "2026-12-31 05.03.2026", "CON.txt", "%41%ff%",
		"$1 {name} ${x}", "a/b:c", "x\x00y", "((([[[{{{", ")))"}
	r := rand.New(rand.NewSource(2))
	ran := map[string]bool{}
	for i := 0; i < 3000; i++ {
		for _, step := range randomProtocol(r).Actions {
			if !slices.Contains(setB, step.Action.Type()) {
				continue
			}
			switch a := step.Action.(type) {
			case *Strip: // random texts are never a class or a date format
				a.Class = stripClasses[r.Intn(len(stripClasses))] + "," + stripClasses[r.Intn(len(stripClasses))]
			case *ReformatDate:
				a.To, a.From, a.Shift = "DD.MM.YYYY", "YYYY-MM-DD;YYYYMMDD", ""
			}
			step.Enabled = true
			p := &Protocol{Version: Version, Actions: []Step{step}}
			if HasErrors(Validate(p)) {
				p.Actions[0].OnlyIf, p.Actions[0].Within = "", ""
				if HasErrors(Validate(p)) {
					continue
				}
			}
			ran[step.Action.Type()] = true
			yaml := save(t, p, YAML)
			func() {
				defer func() {
					if x := recover(); x != nil {
						t.Fatalf("panic: %v\n%s", x, yaml)
					}
				}()
				for k, got := range renameAllBut(t, yaml, "name.empty", names...) {
					if !utf8.ValidString(got) {
						t.Fatalf("%q became %q, which is not text\n%s", names[k], got, yaml)
					}
				}
			}()
		}
	}
	for _, typ := range setB {
		if !ran[typ] {
			t.Errorf("%s never ran", typ)
		}
	}
}

// One compiled action serves many files at once; run with -race.
func TestSetBIsSafeForConcurrentCalls(t *testing.T) {
	var steps []Transform
	for _, a := range []Action{
		&ReplaceList{Pairs: []Pair{{"_{name}_", "#"}, {"f", "g"}}},
		&Crop{After: "<{name}>", Occurrence: OccurrenceFirst},
		&Case{To: "upper", Exceptions: "g"},
		&Transliterate{},
		&ReformatDate{To: "YYYY", From: "YYYY-MM-DD"},
	} {
		step, ps := a.Compile()
		if len(ps) > 0 {
			t.Fatal(ps)
		}
		steps = append(steps, step)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 300 {
				stem := fmt.Sprintf("n%d", i)
				ctx := &FileCtx{Entry: &FileEntry{Dir: "/d", Name: stem}, Index: i, Total: 300, Stem: stem}
				text := "f_" + stem + "_ é 2026-01-02"
				for _, step := range steps {
					var err error
					if text, err = step(text, ctx); err != nil {
						t.Errorf("file %d: %v", i, err)
						return
					}
				}
				if text != "g# E 2026" {
					t.Errorf("file %d: got %q", i, text)
					return
				}
			}
		}()
	}
	wg.Wait()
}
