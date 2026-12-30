package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brr/core"
	"brr/platform"
)

// The pictures of testdata/pages are pages 33 to 36 of a copy of Alice's
// Adventures in Wonderland printed in 1901, as the Internet Archive scanned
// them, at half their size and in grey. Page 33 has its number beside the
// running head at the right, 34 under the text of a chapter's first page,
// 35 close to the edge of the picture, 36 beside the running head at the left.

// The careful reading is made by a process of its own, which is this
// program again: see text.go.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--read-text" {
		readTextFor(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}

// TestThePageNumbersOfScannedPagesAreRead reads real scans with the
// system's reader. BRR_PAGES names another folder of scans to try, and
// BRR_PAGES_WELL=1 adds the slower reading, which takes half a minute to
// start.
func TestThePageNumbersOfScannedPagesAreRead(t *testing.T) {
	if !platform.CanReadText() {
		t.Skip("this system reads no text in pictures")
	}
	dir, want := filepath.Join("testdata", "pages"), "33.jpg | 34.jpg | 35.jpg | 36.jpg"
	if other := os.Getenv("BRR_PAGES"); other != "" {
		dir, want = other, ""
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	in, problems := core.Scan(context.Background(), core.ScanOptions{In: []string{dir}})
	if len(problems) > 0 || len(in.Files) == 0 {
		t.Fatalf("%s: %d files, %v", dir, len(in.Files), problems)
	}
	if _, err := platform.ReadText(in.Files[0].Path(), []platform.Part{{X: 0, Y: 0, W: 1, H: 1}}, false); err != nil && strings.Contains(err.Error(), "Vision gave no reason") {
		t.Skip("Vision cannot read here, as in a sandbox that hides the system's folders")
	}
	p, _, problems := core.Load(strings.NewReader("version: 1\nactions:\n  - {type: template, text: \"{page.number}\"}\n"), core.YAML, "test.yaml")
	chain, more := core.Compile(p)
	if problems = append(problems, more...); core.HasErrors(problems) {
		t.Fatal(problems)
	}
	// A reading that fails is said: the engine keeps it to itself, and a
	// page is then only without a number.
	said := func(read core.TextReader, level string) core.TextReader {
		return func(ctx context.Context, path string, parts []core.Part) (core.TextRead, error) {
			text, err := read(ctx, path, parts)
			if err != nil {
				t.Logf("%s reading of %s: %v", level, filepath.Base(path), err)
			}
			return text, err
		}
	}
	in.ReadText = said(textReader(false), "quick")
	if os.Getenv("BRR_PAGES_WELL") != "" {
		in.ReadTextWell = said(textReader(true), "careful")
	}
	began := time.Now()
	in.Reading = func(done, total int, again bool) {
		if done == total {
			t.Logf("%d pictures read in %s (again: %t)", total, time.Since(began).Round(time.Millisecond), again)
		}
	}
	chain.Prepare(context.Background(), &in)
	var got []string
	for _, item := range chain.Preview(in).Items {
		got = append(got, item.To)
		for _, issue := range item.Issues {
			got = append(got, "("+issue.Message+")")
		}
	}
	t.Log(strings.Join(got, " | "))
	if want != "" && strings.Join(got, " | ") != want {
		t.Errorf("\n got %s\nwant %s", strings.Join(got, " | "), want)
	}
}
