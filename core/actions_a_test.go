package core

import "testing"

func TestSetA(t *testing.T) {
	runCases(t, []renameCase{
		{"replace", `  - {type: replace, find: IMG_, with: Photo_}`, "IMG_1.jpg img_2.jpg", "Photo_1.jpg img_2.jpg", ""},
		{"replace ignores the extension by default", `  - {type: replace, find: jpg, with: x}`, "jpg.jpg", "x.jpg", ""},
		{"replace every occurrence", `  - {type: replace, find: a, with: o}`, "banana.txt", "bonono.txt", ""},
		{"replace ignore case", `  - {type: replace, find: img, with: p, ignore_case: true}`, "IMG_Img.jpg", "p_p.jpg", ""},
		{"replace first", `  - {type: replace, find: a, with: o, occurrence: first}`, "banana", "bonana", ""},
		{"replace last", `  - {type: replace, find: a, with: o, occurrence: last}`, "banana", "banano", ""},
		{"replace second", `  - {type: replace, find: a, with: o, occurrence: 2}`, "banana", "banona", ""},
		{"replace second from the end", `  - {type: replace, find: a, with: o, occurrence: -2}`, "banana", "banona", ""},
		{"replace an occurrence that is not there", `  - {type: replace, find: a, with: o, occurrence: 9}`, "banana", "banana", ""},
		{"replace whole words", `  - {type: replace, find: cat, with: dog, whole_words: true}`, "cat concat cat_x my-cat", "dog concat cat_x my-dog", ""},
		{"replace at start", `  - {type: replace, find: ab, with: X, where: start}`, "abab", "Xab", ""},
		{"replace at end", `  - {type: replace, find: ab, with: X, where: end}`, "abab", "abX", ""},
		{"replace keeps regex characters literal", `  - {type: replace, find: "a+c [1]", with: x}`, "a+c [1]|aac [1]|ac 1", "x|aac [1]|ac 1", "|"},
		{"replace keeps a dollar literal", `  - {type: replace, find: a, with: "$1"}`, "a", "$1", ""},
		{"wildcard star", `  - {type: replace, find: "IMG_*_x", with: "P$1", wildcards: true}`, "IMG_12_x_x", "P12_x", ""},
		{"wildcard final star runs to the end", `  - {type: replace, find: "IMG_*", with: "Photo", wildcards: true}`, "IMG_0042", "Photo", ""},
		{"wildcard question mark", `  - {type: replace, find: "a?c", with: "$1", wildcards: true}`, "abc-axc-ac", "b-x-ac", ""},
		{"wildcard reorders parts", `  - {type: replace, find: "* - *", with: "$2 - $1", wildcards: true}`, "Artist - Title.mp3", "Title - Artist.mp3", "|"},
		{"regex", `  - {type: regex, pattern: '(\d{4})-(\d{2})', with: "$2-$1"}`, "2026-12.txt", "12-2026.txt", ""},
		{"regex backslash group", `  - {type: regex, pattern: '(a)(b)', with: '\2\1'}`, "ab", "ba", ""},
		{"regex named group", `  - {type: regex, pattern: '(?<y>\d{4})', with: "[${y}]"}`, "in 2026", "in [2026]", "|"},
		{"regex whole match", `  - {type: regex, pattern: '\d+', with: "<$&>"}`, "a12b3", "a<12>b<3>", ""},
		{"regex literal dollar", `  - {type: regex, pattern: 'x', with: "$$5"}`, "x", "$5", ""},
		{"regex lookahead", `  - {type: regex, pattern: 'a(?=b)', with: "X"}`, "abac", "Xbac", ""},
		{"regex backreference", `  - {type: regex, pattern: '(.)\1', with: "$1"}`, "aabbc", "abc", ""},
		{"regex ignore case first", `  - {type: regex, pattern: 'a', with: "_", ignore_case: true, occurrence: first}`, "AaA", "_aA", ""},
		{"regex on the full name", `  - {type: regex, pattern: '\.jpeg$', with: ".jpg", target: full}`, "a.jpeg", "a.jpg", ""},
		{"add prefix", `  - {type: add_prefix, text: "2026_"}`, "a.txt b", "2026_a.txt 2026_b", ""},
		{"add suffix", `  - {type: add_suffix, text: _old}`, "a.txt b", "a_old.txt b_old", ""},
		{"add suffix to the extension", `  - {type: add_suffix, text: .bak, target: full}`, "a.txt", "a.txt.bak", ""},
		{"insert at start by default", `  - {type: insert, text: X}`, "abc", "Xabc", ""},
		{"insert at position", `  - {type: insert, text: X, at: 2}`, "abcd", "abXcd", ""},
		{"insert from the end", `  - {type: insert, text: X, at: -1}`, "abcd", "abcXd", ""},
		{"insert at end", `  - {type: insert, text: X, at: end}`, "abcd.txt", "abcdX.txt", ""},
		{"insert past the end", `  - {type: insert, text: X, at: 99}`, "ab", "abX", ""},
		{"insert counts visible characters", `  - {type: insert, text: X, at: 1}`, "e\u0301a|👨‍👩‍👧b", "e\u0301Xa|👨‍👩‍👧Xb", "|"},
		{"insert before a text", `  - {type: insert, text: X, before: "-"}`, "a-b-c", "aX-b-c", ""},
		{"insert after a text", `  - {type: insert, text: X, after: "-"}`, "a-b-c", "a-Xb-c", ""},
		{"insert after every match", `  - {type: insert, text: X, after: "-", occurrence: all}`, "a-b-c", "a-Xb-Xc", ""},
		{"insert before a text that is missing", `  - {type: insert, text: X, before: "+"}`, "a-b", "a-b", ""},
		{"insert overwrite", `  - {type: insert, text: XY, at: 1, overwrite: true}`, "abcd", "aXYd", ""},
		{"insert overwrite past the end", `  - {type: insert, text: XYZ, at: 3, overwrite: true}`, "abcd", "abcXYZ", ""},
		{"insert every", `  - {type: insert, text: "-", every: 2}`, "abcdef abc", "ab-cd-ef ab-c", ""},
		{"remove", `  - {type: remove, text: " copy"}`, "a copy copy.txt", "a.txt", "|"},
		{"remove with wildcards", `  - {type: remove, text: "(*)", wildcards: true}`, "a (1) b (22).txt", "a  b .txt", "|"},
		{"remove last", `  - {type: remove, text: "-", occurrence: last}`, "a-b-c", "a-bc", ""},
		{"remove prefix", `  - {type: remove_prefix, text: IMG_}`, "IMG_IMG_1 xIMG_2", "IMG_1 xIMG_2", ""},
		{"remove prefix ignore case", `  - {type: remove_prefix, text: img_, ignore_case: true}`, "IMG_1", "1", ""},
		{"remove suffix", `  - {type: remove_suffix, text: _old}`, "a_old_old.txt a_oldx.txt", "a_old.txt a_oldx.txt", ""},
		{"remove chars from start", `  - {type: remove_chars, count: 2}`, "abcdef.txt", "cdef.txt", ""},
		{"remove chars from end", `  - {type: remove_chars, count: 2, from: end}`, "abcdef.txt", "abcd.txt", ""},
		{"remove chars at an offset", `  - {type: remove_chars, count: 2, at: 1}`, "abcdef", "adef", ""},
		{"remove chars at an offset from the end", `  - {type: remove_chars, count: 2, from: end, at: 1}`, "abcdef", "abcf", ""},
		{"remove more chars than there are", `  - {type: remove_chars, count: 9}`, "abc", "", ""},
	})
}

func TestCommonAttributes(t *testing.T) {
	runCases(t, []renameCase{
		{"steps run in order", "  - {type: add_prefix, text: a}\n  - {type: add_prefix, text: b}\n  - {type: replace, find: ba, with: X}", "f.txt", "Xf.txt", ""},
		{"a disabled step is skipped", "  - {type: add_prefix, text: a, enabled: false}\n  - {type: add_suffix, text: z}", "f", "fz", ""},
		{"target extension", `  - {type: replace, find: jpeg, with: jpg, target: extension}`, "jpeg.jpeg", "jpeg.jpg", ""},
		{"target extension can remove it", `  - {type: remove, text: txt, target: extension}`, "a.txt", "a", ""},
		{"target extension skips folders", `  - {type: add_prefix, text: x, target: extension}`, "v1.2/ a.b", "v1.2 a.xb", ""},
		{"folders have no extension", `  - {type: add_suffix, text: _x}`, "v1.2/ v1.2", "v1.2_x v1_x.2", ""},
		{"a leading dot is not an extension", `  - {type: add_suffix, text: _x}`, ".gitignore", ".gitignore_x", ""},
		{"only_if", `  - {type: add_prefix, text: p_, only_if: '\.jpg$'}`, "a.jpg a.png", "p_a.jpg a.png", ""},
		{"only_if sees the result of earlier steps", "  - {type: add_prefix, text: x}\n  - {type: add_suffix, text: y, only_if: '^xa'}", "a b", "xay xb", ""},
		{"within", `  - {type: replace, find: a, with: A, within: '\(.*?\)'}`, "a (banana) a (a).txt", "a (bAnAnA) a (A).txt", "|"},
		{"within applies the action to each match", `  - {type: add_prefix, text: "#", within: '\d+'}`, "a1b22", "a#1b#22", ""},
	})
}

func TestTokens(t *testing.T) {
	runCases(t, []renameCase{
		{"counter", `  - {type: add_prefix, text: "{counter}_"}`, "a b c", "1_a 2_b 3_c", ""},
		{"counter with digits", `  - {type: add_suffix, text: "_{counter:3}"}`, "a.txt b.txt", "a_001.txt b_002.txt", ""},
		{"name and ext are the original ones", "  - {type: add_prefix, text: x}\n  - {type: add_suffix, text: \"-{name}-{ext}\"}", "a.txt", "xa-a-txt.txt", ""},
		{"part of a token", `  - {type: add_prefix, text: "{name:3}_{name:-2}_{name:2:}_"}`, "abcdef", "abc_ef_cdef_abcdef", ""},
		{"fallback for an empty value", `  - {type: add_suffix, text: "{ext|none}", target: full}`, "a.txt b", "a.txttxt bnone", ""},
		{"literal braces", `  - {type: add_prefix, text: "{{x}}"}`, "a", "{x}a", ""},
		{"token in a search field", `  - {type: remove, text: "{ext}"}`, "txt-a.txt", "-a.txt", ""},
		{"token value is literal in a search", `  - {type: remove, text: "{name:1}", wildcards: true}`, "*a*b", "ab", ""},
		{"token in a replacement", `  - {type: replace, find: X, with: "{counter}"}`, "aX bX", "a1 b2", ""},
		{"token next to a group", `  - {type: regex, pattern: '(\d+)', with: "$1-{counter}"}`, "a7 b8", "a7-1 b8-2", ""},
		{"regex quantifier braces are untouched", `  - {type: regex, pattern: '\d{2}', with: "N"}`, "a123", "aN3", ""},
	})
}

func TestValidation(t *testing.T) {
	cases := []struct{ name, chain, want string }{
		{"required", `  - {type: replace, with: x}`, "field.required@/actions/0/find"},
		{"every problem is reported", "  - {type: replace}\n  - {type: regex, pattern: '('}\n  - {type: remove_chars, count: 0}",
			"field.required@/actions/0/find regex.invalid@/actions/1/pattern field.range@/actions/2/count"},
		{"enum", `  - {type: replace, find: a, where: middle}`, "field.enum@/actions/0/where"},
		{"target", `  - {type: add_prefix, text: a, target: stem}`, "field.enum@/actions/0/target"},
		{"only_if pattern", `  - {type: add_prefix, text: a, only_if: '['}`, "regex.invalid@/actions/0/only_if"},
		{"within pattern", `  - {type: add_prefix, text: a, within: '(?<'}`, "regex.invalid@/actions/0/within"},
		{"unknown token", `  - {type: add_prefix, text: "{nope}"}`, "token.unknown@/actions/0/text"},
		{"unclosed token", `  - {type: add_prefix, text: "a{name"}`, "token.syntax@/actions/0/text"},
		{"stray closing brace", `  - {type: add_prefix, text: "a}"}`, "token.syntax@/actions/0/text"},
		{"bad token option", `  - {type: add_prefix, text: "{counter:x}"}`, "token.option@/actions/0/text"},
		{"token in a replacement", `  - {type: replace, find: a, with: "{nope}"}`, "token.unknown@/actions/0/with"},
		{"missing group", `  - {type: regex, pattern: '(a)', with: "$2"}`, "regex.group@/actions/0/with"},
		{"missing named group", `  - {type: regex, pattern: '(a)', with: "${x}"}`, "regex.group@/actions/0/with"},
		{"insert modes conflict", `  - {type: insert, text: a, at: 2, before: x}`, "field.conflict@/actions/0/at"},
		{"a disabled step is not checked", `  - {type: regex, pattern: '(', enabled: false}`, ""},
		{"unknown action type", `  - {type: frobnicate, level: 3}`, "action.unknown@/actions/0/type"},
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
