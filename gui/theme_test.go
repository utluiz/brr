package gui

import (
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The colours of every mode are in frontend/theme.css. These tests keep
// them readable, and keep them the only colours there are.

// tokens reads the colours of theme.css: name to its digits, six of them, or
// eight when the colour lets through what is under it. The light page is
// the first :root; the dark one is the block right after it.
func tokens(t *testing.T) (light, dark map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("frontend/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	sheet := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(raw), "")
	at := strings.Index(sheet, "@media (prefers-color-scheme: dark) {")
	if at < 0 {
		t.Fatal("theme.css has no block for the dark page")
	}
	end := strings.Index(sheet[at:], "\n}\n")
	if end < 0 {
		t.Fatal("theme.css: the block for the dark page does not end")
	}
	token := regexp.MustCompile(`--([a-z0-9-]+):\s*#([0-9a-f]{8}|[0-9a-f]{6})\s*;`)
	read := func(part string) map[string]string {
		out := map[string]string{}
		for _, m := range token.FindAllStringSubmatch(part, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	return read(sheet[:at]), read(sheet[at : at+end])
}

// brandColours are the icon's own: the same on a light and on a dark page.
var brandColours = map[string]bool{"pine": true, "pine-light": true, "pine-dark": true, "cream": true, "mint": true}

// palette is the solid colours: name to the light and the dark value.
func palette(t *testing.T) map[string][2]rgb {
	t.Helper()
	light, dark := tokens(t)
	out := map[string][2]rgb{}
	for name, l := range light {
		if d := dark[name]; len(l) == 6 && len(d) == 6 {
			out[name] = [2]rgb{hex(l), hex(d)}
		}
	}
	return out
}

// share is how much of a colour of eight digits shows: its last two.
func share(digits string) float64 {
	n, _ := strconv.ParseUint(digits[6:], 16, 8)
	return float64(n) / 255
}

type rgb [3]float64

func hex(s string) rgb {
	var c rgb
	for i := range c {
		n, _ := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		c[i] = float64(n) / 255
	}
	return c
}

// over is the colour c at the given share on top of under.
func (c rgb) over(under rgb, share float64) rgb {
	var out rgb
	for i := range out {
		out[i] = c[i]*share + under[i]*(1-share)
	}
	return out
}

// contrast is the WCAG contrast ratio of two colours.
func contrast(a, b rgb) float64 {
	light := func(c rgb) float64 {
		var l float64
		for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
			v := c[i]
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			l += weight * v
		}
		return l
	}
	la, lb := light(a), light(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestThemeIsReadable(t *testing.T) {
	colours := palette(t)
	light, _ := tokens(t)
	pairs := []struct {
		on, under string
		least     float64
	}{
		// Text on every surface it sits on, a selected row among them.
		{"text", "bg", 4.5}, {"text", "bg-2", 4.5}, {"text", "bg-3", 4.5}, {"text", "sel", 4.5},
		{"text-2", "bg", 4.5}, {"text-2", "bg-2", 4.5}, {"text-2", "sel", 4.5}, {"text-2", "stripe", 4.5},
		// What changes in a name: on a row, on a selected row, on its own mark.
		{"ok", "bg", 4.5}, {"ok", "sel", 4.5}, {"ok", "ok-bg", 4.5}, {"ok", "stripe", 4.5},
		{"danger", "bg", 4.5}, {"danger", "sel", 4.5}, {"danger", "danger-bg", 4.5}, {"danger", "stripe", 4.5},
		{"text", "danger-bg", 4.5},
		// What is written another way, and what is put in another place: as
		// what arrives in the new name, as what goes in the old one.
		{"change", "bg", 4.5}, {"change", "sel", 4.5}, {"change", "change-bg", 4.5}, {"change", "stripe", 4.5}, {"text", "change-bg", 4.5},
		{"move", "bg", 4.5}, {"move", "sel", 4.5}, {"move", "move-bg", 4.5}, {"move", "stripe", 4.5}, {"text", "move-bg", 4.5},
		// What is filled with the accent.
		{"on-accent", "accent", 4.5}, {"on-accent", "accent-2", 4.5},
		{"brand", "bg", 4.5},
		// Not text: a focus ring, the border of what is switched on, the edge of a selected row.
		{"accent", "bg", 3}, {"accent", "sel", 3},
	}
	for scheme, name := range []string{"light", "dark"} {
		get := func(token string) rgb {
			if token == "stripe" { // --stripe is a little of the text over the background
				return colours["text"][scheme].over(colours["bg"][scheme], share(light["stripe"]))
			}
			pair, ok := colours[token]
			if !ok {
				t.Fatalf("theme.css has no --%s with a light and a dark value", token)
			}
			return pair[scheme]
		}
		for _, p := range pairs {
			if got := contrast(get(p.on), get(p.under)); got < p.least {
				t.Errorf("%s: --%s on --%s has a contrast of %.2f, under %.1f", name, p.on, p.under, got, p.least)
			}
		}
		// What is selected is a tint: much closer to the background than to
		// the accent, so the text of the list stays readable on it.
		if tint, fill := contrast(get("sel"), get("bg")), contrast(get("accent"), get("bg")); tint >= fill || tint > 1.8 {
			t.Errorf("%s: --sel stands %.2f off the background, the accent %.2f", name, tint, fill)
		}
	}
}

// The dark page has a value for every colour of the light one, and a colour
// that lets through what is under it is the text or the accent of its own
// page, by the same share on both.
func TestTheDarkPageHasEveryColour(t *testing.T) {
	light, dark := tokens(t)
	if len(light) < 25 || len(dark) < 20 {
		t.Fatalf("read %d light and %d dark colours only", len(light), len(dark))
	}
	for name, l := range light {
		d, ok := dark[name]
		switch {
		case brandColours[name]:
			if ok {
				t.Errorf("--%s is the brand's own colour: it has no dark value", name)
			}
		case !ok:
			t.Errorf("--%s has no value on the dark page", name)
		case len(l) != len(d):
			t.Errorf("--%s is #%s on the light page and #%s on the dark one: one lets through, the other does not", name, l, d)
		}
	}
	for name := range dark {
		if _, ok := light[name]; !ok {
			t.Errorf("--%s is on the dark page only", name)
		}
	}
	through := map[string]string{
		"line": "text", "edge": "text", "stripe": "text", "hover": "text",
		"accent-bg": "accent", "mark": "accent", "accent-edge": "accent",
	}
	for name, of := range through {
		for page, colours := range map[string]map[string]string{"light": light, "dark": dark} {
			if got := colours[name]; len(got) != 8 || got[:6] != colours[of] {
				t.Errorf("%s: --%s is #%s, not --%s (#%s) let through", page, name, got, of, colours[of])
			}
		}
		if len(light[name]) == 8 && len(dark[name]) == 8 && light[name][6:] != dark[name][6:] {
			t.Errorf("--%s lets %s through on the light page and %s on the dark one", name, light[name][6:], dark[name][6:])
		}
	}
}

// The window is the system's web view, and the oldest macOS the programs
// run on is 13.0, whose web view is that of Safari 16.1. A page that uses
// something newer shows wrong there, or not at all, and nothing says so.
func TestThePagesNeedNoNewerWebViewThanMacOS13(t *testing.T) {
	newer := map[string][]struct{ what, since string }{
		".css": {
			{`light-dark(`, "Safari 17.5: a token that holds it colours nothing"},
			{`color-mix(`, "Safari 16.2"},
			{`(from `, "relative colours, Safari 16.4"},
			{`@starting-style`, "Safari 17.5"},
			{`@scope`, "Safari 17.4"},
			{`@property`, "Safari 16.4"},
			{`:popover-open`, "Safari 17"},
			{`text-wrap`, "Safari 17.4"},
			{`linear(`, "Safari 17.2"},
		},
		".js": {
			{`(?<=`, "a lookbehind, Safari 16.4: the whole file fails to load"},
			{`(?<!`, "a lookbehind, Safari 16.4: the whole file fails to load"},
			{`Object.groupBy`, "Safari 17.4"},
			{`Map.groupBy`, "Safari 17.4"},
			{`Promise.withResolvers`, "Safari 17.4"},
			{`Array.fromAsync`, "Safari 16.4"},
			{`AbortSignal.any`, "Safari 17.4"},
			{`URL.canParse`, "Safari 17"},
			{`showPopover(`, "Safari 17"},
			{`requestIdleCallback`, "no Safari has it"},
		},
	}
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	ranged := regexp.MustCompile(`@media[^{]*[<>]`) // (width >= 600px), Safari 16.4
	files := 0
	err := filepath.WalkDir("frontend", func(path string, entry fs.DirEntry, err error) error {
		list, known := newer[filepath.Ext(path)]
		if err != nil || entry.IsDir() || !known {
			return err
		}
		files++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := comment.ReplaceAllString(string(raw), "")
		for _, n := range list {
			if strings.Contains(text, n.what) {
				t.Errorf("%s uses %s (%s)", path, n.what, n.since)
			}
		}
		if filepath.Ext(path) != ".css" {
			return nil
		}
		if found := ranged.FindString(text); found != "" {
			t.Errorf("%s compares in a media query, %q (Safari 16.4): use min-width and max-width", path, found)
		}
		// A rule written inside another rule, Safari 17.2: only an at-rule holds rules.
		var open []string
		start := 0
		for i, ch := range text {
			switch ch {
			case '{':
				prelude := strings.TrimSpace(text[start:i])
				if len(open) > 0 && !strings.HasPrefix(open[len(open)-1], "@") {
					t.Errorf("%s nests %q inside %q (Safari 17.2)", path, prelude, open[len(open)-1])
				}
				open, start = append(open, prelude), i+1
			case '}':
				if len(open) > 0 {
					open = open[:len(open)-1]
				}
				start = i + 1
			case ';':
				start = i + 1
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 8 {
		t.Errorf("looked at %d files only", files)
	}
}

// Every other stylesheet takes its colours, its fonts and its corners from
// theme.css: none names one of its own.
func TestOnlyTheThemeNamesColoursFontsAndCorners(t *testing.T) {
	colour := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|light-dark|color-mix|color)\(` +
		`|\b(Canvas|CanvasText|AccentColor|AccentColorText|Highlight|HighlightText|GrayText|ButtonFace|ButtonText|Field|FieldText|LinkText)\b` +
		`|\b(white|black|red|green|blue|gray|grey|silver|yellow|orange)\b`)
	family := regexp.MustCompile(`system-ui|-apple-system|ui-monospace|sans-serif|\bserif\b|monospace|Segoe|Menlo|Consolas|SFMono|Helvetica|Arial`)
	corner := regexp.MustCompile(`\b([4-9]|[1-9][0-9]+)(\.[0-9]+)?(px|em|rem)\b`) // up to 3px is a mark's own; more is a part's
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	block := regexp.MustCompile(`\{([^{}]*)\}`)
	quoted := regexp.MustCompile(`"[^"]*"|'[^']*'`)

	sheets := 0
	err := filepath.WalkDir("frontend", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".css" || path == filepath.Join("frontend", "theme.css") {
			return err
		}
		sheets++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, body := range block.FindAllStringSubmatch(comment.ReplaceAllString(string(raw), ""), -1) {
			for _, declaration := range strings.Split(body[1], ";") {
				property, value, ok := strings.Cut(declaration, ":")
				property, declaration = strings.TrimSpace(property), strings.TrimSpace(declaration)
				if !ok || strings.HasPrefix(property, "grid-") {
					continue
				}
				if found := colour.FindString(quoted.ReplaceAllString(value, "")); found != "" {
					t.Errorf("%s names the colour %s in %q: use one of theme.css", path, found, declaration)
				}
				if found := family.FindString(value); found != "" && (property == "font" || property == "font-family") {
					t.Errorf("%s names the font %s in %q: use --font or --mono of theme.css", path, found, declaration)
				}
				if found := corner.FindString(value); found != "" && strings.HasPrefix(property, "border") && strings.HasSuffix(property, "radius") {
					t.Errorf("%s rounds a corner by %s in %q: use --r-1 to --r-4 or --r-pill of theme.css", path, found, declaration)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if sheets < 3 {
		t.Errorf("looked at %d stylesheets only", sheets)
	}
}

// The parts every mode is built from are defined once, in theme.css: a
// mode that defined one again would look its own way.
func TestThePartsAreDefinedOnce(t *testing.T) {
	theme, err := os.ReadFile("frontend/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"--font:", "--mono:", "--size:", "--h:", "--h-2:", "--r-1:", "--r-2:", "--r-3:", "--r-4:", "--r-pill:", "--ring:", "--pop:"} {
		if !strings.Contains(string(theme), token) {
			t.Errorf("theme.css has no %s", strings.TrimSuffix(token, ":"))
		}
	}
	// The start of the rule that makes each part what it is.
	parts := []string{
		"body { background", ".files td {", ".files th {", ".files tr.sel td {", ".tree .sel {", ".tree summary, .tree .leaf {",
		"\nfieldset {\n  margin", "\n.link {", "\ndialog {", "\nfooter { display: flex",
	}
	for _, part := range parts {
		if !strings.Contains(string(theme), part) {
			t.Errorf("theme.css does not define %q", part)
		}
	}
	once := regexp.MustCompile(`(?m)^(\.files (td|th|tr\.sel td)|\.tree \.sel|\.tree summary[^{]*|\.link|dialog|ins|del|ins, del) \{`)
	for _, mode := range Modes {
		path := fmt.Sprintf("frontend/modes/%s/style.css", mode.ID)
		sheet, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, again := range once.FindAllString(string(sheet), -1) {
			t.Errorf("%s defines %q again: that part is theme.css's", path, strings.TrimSuffix(again, " {"))
		}
		for _, own := range []string{"background: var(--bg);\n  color: var(--text)", "box-sizing"} {
			if strings.Contains(string(sheet), own) {
				t.Errorf("%s sets up the page itself (%q): theme.css does", path, own)
			}
		}
	}
}

// Every mode's page takes the theme first, so that the mode can lay out
// what the theme colours.
func TestEveryModeUsesTheTheme(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	if status := call(t, server, "/theme.css", nil, nil); status != http.StatusOK {
		t.Fatalf("/theme.css: status %d", status)
	}
	for _, mode := range Modes {
		page, err := os.ReadFile(fmt.Sprintf("frontend/modes/%s/index.html", mode.ID))
		if err != nil {
			t.Fatal(err)
		}
		theme := strings.Index(string(page), `href="/theme.css"`)
		own := strings.Index(string(page), `href="style.css"`)
		if theme < 0 || own < 0 || theme > own {
			t.Errorf("mode %s: the page must link /theme.css before its own style.css", mode.ID)
		}
	}
}
