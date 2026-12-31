package core

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// planNames lists the new names of a preview, each followed by what is
// wrong with it.
func planNames(chain *Chain, in Input) string {
	var got []string
	for _, item := range chain.Preview(in).Items {
		got = append(got, item.To)
		for _, issue := range item.Issues {
			got = append(got, "("+issue.Message+")")
		}
	}
	return strings.Join(got, " | ")
}

// From the files of a folder to their new names: what is inside a photo
// and a font goes into the name, and only what a rule asks for is read.
func TestTokensOfWhatIsInsideAFile(t *testing.T) {
	dir := t.TempDir()
	for from, to := range map[string]string{
		"imageio.jpg": "a-photo.jpg", "imageio-upright.heic": "b-upright.heic", "imageio-scan.jpg": "c-scan.jpg", "imageio-plain.png": "d-plain.png",
	} {
		must(t, os.WriteFile(filepath.Join(dir, to), picture(t, from), 0o644))
	}
	font := fontOf("OTTO", 0, fontNameTable(fontName{fontWindows, 1, 0x0409, fontFamily, "Fira Sans"}, fontName{fontWindows, 1, 0x0409, fontStyle, "Bold Italic"},
		fontName{fontWindows, 1, 0x0409, fontFullName, "Fira Sans Bold Italic"}, fontName{fontWindows, 1, 0x0409, fontVersion, "Version 4.203"}))
	must(t, os.WriteFile(filepath.Join(dir, "e-font.otf"), font, 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("\xff\xd8 not a photo"), 0o644))
	must(t, os.Mkdir(filepath.Join(dir, "folder.jpg"), 0o755))
	scan := func() Input {
		in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
		if len(ps) > 0 || len(in.Files) != 7 {
			t.Fatalf("scan: %d files, %v", len(in.Files), ps)
		}
		return in
	}
	// Files are listed by name: a-photo, b-upright, c-scan, d-plain, e-font, folder.jpg, notes.
	names := func(lines string, selected ...bool) (string, Input) {
		chain, in := mustCompile(t, actions(lines)), scan()
		if selected != nil {
			in.Selected = selected
		}
		chain.Prepare(context.Background(), &in)
		return planNames(chain, in), in
	}

	got, _ := names(`  - {type: template, text: "{image.width}x{image.height} {photo.camera|none} {taken:YYYYMMDD-hhmmss|undated}"}`)
	want := "32x24 Canon EOS R5 20190517-140305.jpg | 48x64 iPhone 15 Pro 20211231-235958.heic | 32x24 none 20010203-040506.jpg | 32x24 none undated.png | " +
		"x none undated.otf | x none undated | x none undated.txt"
	if got != want {
		t.Errorf("template:\n got %s\nwant %s", got, want)
	}

	// Every token of a photo, in a field of another action, for the one
	// file that is selected.
	got, in := names(`  - {type: add_prefix, text: "{photo.make}.{photo.lens:4}.{photo.iso}.{photo.aperture}.{photo.shutter}.{photo.focal}.{photo.latitude}.{photo.longitude}.{photo.title}.{photo.author}.{photo.keywords}.{photo.rating}_"}`,
		true, false, false, false, false, false, false)
	if want := "Canon.RF50.400.2.8.1-250.50.-23.55052.-46.63331.Praça da Sé.Ana Souza.são paulo, praça.4_a-photo.jpg"; !strings.HasPrefix(got, want+" | b-upright.heic | ") {
		t.Errorf("prefix:\n got %s\nwant %s", got, want)
	}
	if in.Files[0].Image == nil || in.Files[1].Image != nil || in.Files[4].Font != nil {
		t.Errorf("read: %v %v %v", in.Files[0].Image, in.Files[1].Image, in.Files[4].Font)
	}

	// The date a photo was taken, as the step that adds a date writes it.
	// It has the digits the camera wrote: no time zone moves it, and an
	// amount of time does.
	got, _ = names(`  - {type: add_date, source: taken, format: "YYYY-MM-DD hh.mm", timezone: utc, offset: "+1d 2h"}`, true, true, false, true, false, false, false)
	want = "2019-05-18 16.03_a-photo.jpg | 2022-01-02 01.59_b-upright.heic | c-scan.jpg | d-plain.png | (The file does not say when it was taken) | e-font.otf | folder.jpg | notes.txt"
	if got != want {
		t.Errorf("add_date:\n got %s\nwant %s", got, want)
	}

	got, in = names(`  - {type: template, text: "{font.family} - {font.style} ({font.name:4}) v{font.version}"}`, false, false, false, false, true, false, false)
	if !strings.Contains(got, " | Fira Sans - Bold Italic (Fira) v4.203.otf | ") {
		t.Errorf("font: %s", got)
	}
	// Only the font was opened, and of it only what the rule asks for.
	if in.Files[4].Font == nil || in.Files[4].Image != nil || in.Files[0].Image != nil || in.Files[0].Font != nil {
		t.Errorf("read: %+v %+v", in.Files[4].Contents, in.Files[0].Contents)
	}

	// It is read once: a second Prepare keeps what the first one found.
	chain := mustCompile(t, actions(`  - {type: add_suffix, text: " {image.width}"}`))
	in = scan()
	chain.Prepare(context.Background(), &in)
	first := in.Files[0].Image
	if chain.Prepare(context.Background(), &in); first == nil || in.Files[0].Image != first {
		t.Error("the picture was read again")
	}
	// Neither a folder nor a file of another kind is opened for it.
	if !in.Files[5].Contents.Empty() || !in.Files[6].Contents.Empty() || !in.Files[4].Contents.Empty() {
		t.Errorf("read: %+v %+v %+v", in.Files[4].Contents, in.Files[5].Contents, in.Files[6].Contents)
	}

	// A chain that asks for nothing from inside the files reads nothing:
	// a date of the file system, a step that is switched off, braces.
	for _, lines := range []string{`  - {type: add_date, source: created}`, `  - {type: add_date, source: taken, enabled: false}`, `  - {type: add_prefix, text: "{date}_{{taken}}"}`} {
		chain, in := mustCompile(t, actions(lines)), scan()
		if chain.Prepare(context.Background(), &in); !in.Files[0].Contents.Empty() {
			t.Errorf("%s: the photo was read", lines)
		}
	}

	// A preview without Prepare says so on the file, and renames nothing wrongly.
	chain = mustCompile(t, actions(`  - {type: add_prefix, text: "{taken} "}`))
	in = scan()
	if got := planNames(chain, in); !strings.HasPrefix(got, "a-photo.jpg | ({taken}: the file was not read) | ") || !strings.HasSuffix(got, " |  notes.txt") {
		t.Errorf("without Prepare: %s", got)
	}
	// Nor is anything read once the work was called off.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if chain.Prepare(stopped, &in); in.Files[0].Image != nil {
		t.Error("read after the work was called off")
	}

	// A photo that cannot be read is a problem of that photo alone.
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		must(t, os.Chmod(filepath.Join(dir, "c-scan.jpg"), 0))
		got, _ := names(`  - {type: add_prefix, text: "{taken} "}`)
		if !strings.Contains(got, " | c-scan.jpg | ({taken}: the file cannot be read: permission denied) | ") || !strings.HasPrefix(got, "2019-05-17 a-photo.jpg | ") {
			t.Errorf("unreadable: %s", got)
		}
	}
}

// What was read from a song, a video and a document, written into names.
// The readers have tests of their own; here the values are given.
func TestTokensOfSoundVideoAndDocuments(t *testing.T) {
	in := Input{Rules: NameRules{Windows: true}, Files: []FileEntry{
		{Dir: "/d", Name: "a.mp3", Contents: Contents{Audio: &AudioTags{BPM: 87}, Sound: &SoundData{Duration: 205400 * time.Millisecond, Bitrate: 320}}},
		{Dir: "/d", Name: "b.mov", Contents: Contents{Video: &VideoData{Taken: clockTime(2023, 6, 1, 14, 3, 5), Duration: 3723 * time.Second,
			Width: 1920, Height: 1080, FPS: 29.97002997, Codec: "hevc", Make: "Apple", Model: "iPhone 15 Pro"}}},
		{Dir: "/d", Name: "c.mkv", Contents: Contents{Video: &VideoData{Duration: 12 * time.Second, FPS: 24, Make: "GoPro"}}},
		{Dir: "/d", Name: "d.epub", Contents: Contents{Document: &DocumentData{Title: "Dune: Messiah", Author: "Frank Herbert", Created: clockTime(1969, 7, 1, 0, 0, 0),
			Pages: 256, Series: "Dune", SeriesNumber: "2", ISBN: "9780441172696"}}},
		{Dir: "/d", Name: "e.txt"},
	}}
	for text, want := range map[string]string{
		"{audio.bpm} {audio.bpm:4} {audio.duration} {audio.duration:s} {audio.bitrate}":       "87 0087 3m25s 205 320.mp3 |     .mov |     .mkv |     .epub |     .txt",
		"{video.duration}_{video.duration:s}_{video.width}x{video.height}_{video.fps}":        "__x_.mp3 | 1h02m03s_3723_1920x1080_29.97.mov | 12s_12_x_24.mkv | __x_.epub | __x_.txt",
		"{video.codec|?} {video.camera|?} {taken:YYYY-MM-DD hh.mm.ss|?}":                      "? ? ?.mp3 | hevc iPhone 15 Pro 2023-06-01 14.03.05.mov | ? GoPro ?.mkv | ? ? ?.epub | ? ? ?.txt",
		"{document.series|-} {document.series_number|-} {document.title|-} {document.isbn}":   "- - - .mp3 | - - - .mov | - - - .mkv | Dune 2 Dune_ Messiah 9780441172696.epub | - - - .txt",
		"{document.author|-} {document.created:YYYY|-} {document.created|-} {document.pages}": "- - - .mp3 | - - - .mov | - - - .mkv | Frank Herbert 1969 1969-07-01 256.epub | - - - .txt",
	} {
		chain := mustCompile(t, actions(`  - {type: template, text: "`+text+`"}`))
		var got []string
		for _, item := range chain.Preview(in).Items {
			got = append(got, item.To)
		}
		if strings.Join(got, " | ") != want {
			t.Errorf("%s:\n got %s\nwant %s", text, strings.Join(got, " | "), want)
		}
	}
	for d, want := range map[time.Duration][2]string{
		0: {"", ""}, 400 * time.Millisecond: {"0s", "0"}, 45 * time.Second: {"45s", "45"}, 59500 * time.Millisecond: {"1m00s", "60"},
		205 * time.Second: {"3m25s", "205"}, 3600 * time.Second: {"1h00m00s", "3600"}, 100 * time.Hour: {"100h00m00s", "360000"},
	} {
		if got := [2]string{playTime(d, ""), playTime(d, "s")}; got != want {
			t.Errorf("playTime(%v) = %v, want %v", d, got, want)
		}
	}
	for exposure, want := range map[[2]uint32]string{
		{1, 250}: "1-250", {10, 2500}: "1-250", {10, 2134}: "1-213", {1, 8000}: "1-8000", {1, 2}: "1-2", {5, 10}: "1-2", {3, 10}: "0.3", {6, 10}: "0.6",
		{1, 1}: "1", {25, 10}: "2.5", {30, 1}: "30", {0, 10}: "", {1, 0}: "",
	} {
		if got := shutter(exposure[0], exposure[1]); got != want {
			t.Errorf("shutter(%d/%d) = %q, want %q", exposure[0], exposure[1], got, want)
		}
	}
}

// The tokens that read from inside a file, as a list of them shows them.
func TestTheListOfTokensOfWhatIsInsideAFile(t *testing.T) {
	want := map[string][]string{
		groupDate:     {"taken"},
		groupSong:     {"audio.bpm", "audio.duration", "audio.bitrate"},
		groupPicture:  {"photo.camera", "photo.make", "photo.lens", "photo.iso", "photo.aperture", "photo.shutter", "photo.focal", "photo.latitude", "photo.longitude", "photo.title", "photo.author", "photo.keywords", "photo.rating", "image.width", "image.height"},
		groupVideo:    {"video.duration", "video.width", "video.height", "video.fps", "video.codec", "video.camera"},
		groupDocument: {"document.title", "document.author", "document.created", "document.pages", "document.series", "document.series_number", "document.isbn"},
		groupFont:     {"font.family", "font.style", "font.name", "font.version"},
		groupPage:     {"page.number"},
	}
	kinds := map[string]bool{ReadsPage: true} // the text of a picture, which the program's TextReader reads: page.go
	for _, kind := range contentKinds {
		kinds[kind.name] = true
	}
	got := map[string][]string{}
	for _, token := range Tokens() {
		if len(token.reads) == 0 || strings.HasPrefix(token.Name, "audio.") && token.reads[0] == "audio" && token.Name != "audio.bpm" {
			continue
		}
		got[token.Group] = append(got[token.Group], token.Name)
		if token.Help == "" || strings.HasSuffix(token.Help, ".") {
			t.Errorf("{%s}: help %q", token.Name, token.Help)
		}
		for _, kind := range token.reads {
			if !kinds[kind] {
				t.Errorf("{%s} reads %q, which nothing reads", token.Name, kind)
			}
		}
	}
	for group, names := range want {
		if !slices.Equal(got[group], names) {
			t.Errorf("%s:\n got %v\nwant %v", group, got[group], names)
		}
	}
	if len(got) != len(want) {
		t.Errorf("groups: %v", got)
	}
	for text, code := range map[string]string{
		"{video.duration:x}": "token.option", "{audio.duration:m}": "token.option", "{image.width:3}": "token.option", "{photo.camera:x}": "token.option",
		"{taken:QQ}": "token.option", "{document.created:QQ}": "token.option", "{audio.bpm:99}": "token.option", "{photo}": "token.unknown", "{photo.date}": "token.unknown",
	} {
		_, ps := Compile(mustLoad(t, actions(`  - {type: add_prefix, text: "`+text+`"}`)))
		if len(ps) != 1 || ps[0].Code != code || ps[0].Path != "/actions/0/text" {
			t.Errorf("%s: %+v, want %s", text, ps, code)
		}
	}
	// Which files each kind is looked for in.
	for name, want := range map[string]string{
		"a.JPG": "image", "a.heic": "image", "a.CR3": "image", "a.webp": "image", "a.ttf": "font", "a.WOFF": "font", "a.woff2": "", "a.txt": "", "jpg": "", "a.jpg.bak": "",
	} {
		got := ""
		for _, kind := range contentKinds {
			if kind.has(name) && (kind.name == "image" || kind.name == "font") {
				got += kind.name
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// A place that no file has, as a damaged file may give, is no piece of it.
func TestPiecesBeyondTheFile(t *testing.T) {
	file := &pieces{src: bytes.NewReader(make([]byte, 100)), size: 100}
	for _, at := range []struct {
		off int64
		n   int
	}{{math.MaxInt64 - 10, 20}, {math.MaxInt64, 1}, {-1, 4}, {0, -1}, {90, 11}, {101, 0}} {
		if got := file.at(at.off, at.n); got != nil {
			t.Errorf("at(%d, %d) gave %d bytes", at.off, at.n, len(got))
		}
	}
	if got := file.at(90, 10); len(got) != 10 || file.err != nil {
		t.Errorf("the last ten bytes: %d, %v", len(got), file.err)
	}
}

// From real files to names: a video, sound files and documents that other
// programs wrote go through the reading of the folder, the reading of the
// files and the tokens. The readers have tests of their own for what each
// file holds; here the whole way is gone once.
func TestTokensOfRealSoundVideoAndDocuments(t *testing.T) {
	// A Matroska file says when it was made in UTC: the name gets the time of this computer's clock.
	old := time.Local
	time.Local = time.FixedZone("", -3*3600)
	t.Cleanup(func() { time.Local = old })
	dir := t.TempDir()
	for from, to := range map[string]string{
		"video/apple-keys.mov": "a.mov", "video/h264.mkv": "b.mkv", "audio/ffmpeg.opus": "c.opus", "audio/ffmpeg-bpm.mp3": "d.mp3",
		"document/libreoffice.docx": "e.docx", "document/libreoffice.epub": "f.epub", "document/libreoffice.pdf": "g.pdf",
	} {
		data, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(from)))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, to), data, 0o644))
	}
	must(t, os.WriteFile(filepath.Join(dir, "h.txt"), []byte("ftypisom no video, %PDF no document"), 0o644))
	names := func(text string, selected ...bool) (string, Input) {
		chain := mustCompile(t, actions(`  - {type: template, text: "`+text+`"}`))
		in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
		if len(ps) > 0 || len(in.Files) != 8 {
			t.Fatalf("scan: %d files, %v", len(in.Files), ps)
		}
		if selected != nil {
			in.Selected = selected
		}
		chain.Prepare(context.Background(), &in)
		return planNames(chain, in), in
	}
	for text, want := range map[string]string{
		"{video.width}x{video.height} {video.codec|-} {video.fps|-} {video.duration:s|-} {video.camera|-} {taken:YYYYMMDD-hhmmss|-}": "64x36 h264 25 0 iPhone 11 Pro 20190517-140305.mov | " +
			"64x36 h264 25 1 - 20190517-090305.mkv | x - - - - -.opus | x - - - - -.mp3 | x - - - - -.docx | x - - - - -.epub | x - - - - -.pdf | x - - - - -.txt",
		"{audio.title|-} {audio.bpm|-} {audio.bitrate|-} {audio.duration:s|-}": "- - - -.mov | - - - -.mkv | Für Elise _ Live 128 6 0.opus | 夜に駆ける 128 8 0.mp3 | " +
			"- - - -.docx | - - - -.epub | - - - -.pdf | - - - -.txt",
		"{document.title|-} {document.author|-} {document.pages|-} {document.created:YYYY-MM-DD|-}": "- - - -.mov | - - - -.mkv | - - - -.opus | - - - -.mp3 | " +
			"Für Elise _ Notes Clara Schumann 1 2019-05-17.docx | Für Elise _ Notes Clara Schumann - -.epub | Für Elise _ Notes Clara Schumann 1 2026-12-30.pdf | - - - -.txt",
	} {
		if got, _ := names(text); got != want {
			t.Errorf("%s:\n got %s\nwant %s", text, got, want)
		}
	}
	// Only what a rule asks for is read, and only from the selected files.
	_, in := names("{video.codec}", true, true, true, false, false, false, false, false)
	if in.Files[0].Video == nil || in.Files[1].Video == nil || in.Files[2].Video != nil || in.Files[2].Sound != nil || in.Files[4].Document != nil {
		t.Errorf("read for {video.codec}: %+v", in.Files[:5])
	}
}
