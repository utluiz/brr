package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheFileGetsTheNumber(t *testing.T) {
	file := filepath.Join(t.TempDir(), "VERSION")
	holds := func() string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := os.WriteFile(file, []byte("0.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ want, number string }{
		{"keep", "0.1.0"},
		{"patch", "0.1.1"},
		{"0.2.0-rc.1", "0.2.0-rc.1"},
		{"v0.2.0-rc.2", "0.2.0-rc.2"},
		{"patch", "0.2.0"}, // the release the candidates led to
		{"minor", "0.3.0"},
		{"major", "1.0.0"},
	} {
		got, err := set(file, step.want)
		if err != nil || got != step.number {
			t.Fatalf("%s: got %q, %v; want %q", step.want, got, err, step.number)
		}
		if holds() != step.number+"\n" {
			t.Fatalf("%s: the file holds %q, want %q and a line end", step.want, holds(), step.number)
		}
	}

	// What cannot be read changes nothing.
	for _, want := range []string{"", "next", "1.0"} {
		if got, err := set(file, want); err == nil {
			t.Errorf("%q: got %q, want an error", want, got)
		}
		if holds() != "1.0.0\n" {
			t.Fatalf("%q changed the file to %q", want, holds())
		}
	}
	if err := os.WriteFile(file, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := set(file, "patch"); err == nil {
		t.Errorf("a file that holds no number: got %q, want an error", got)
	}
	if got, err := set(filepath.Join(t.TempDir(), "missing"), "patch"); err == nil {
		t.Errorf("no file: got %q, want an error", got)
	}
}
