package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brr/ai"
)

// standIn puts stand-ins in the place of the models of this computer.
func standIn(t *testing.T, offered ...ai.Provider) {
	t.Helper()
	before := models
	models = func() []ai.Provider { return offered }
	t.Cleanup(func() { models = before })
}

// suggest prints the actions a model proposes, in the notations of
// --print, and renames nothing. What it prints runs like any chain.
func TestSuggest(t *testing.T) {
	dir := folder(t, "IMG_1.JPG", "IMG_2.JPG")
	model := &ai.Scripted{ID: "stand-in", Name: "Stand-in", Answers: []string{`{"actions":[{"type":"remove_prefix","text":"IMG_"},{"type":"extension","mode":"lower"}]}`}}
	standIn(t, model)

	code, out, errOut := cli(t, dir, "", "suggest", "drop IMG_ and make the extension small", "--in", ".")
	// The config file on the standard output, and what it does, in plain words, beside it.
	if code != exitOK || !strings.Contains(out, "type: remove_prefix") || !strings.Contains(out, "version: 1") ||
		errOut != "1. Remove “IMG_” from the start of the names that begin with it.\n2. Write the extension in small letters.\n" {
		t.Fatalf("code %d\n%s\n%s", code, out, errOut)
	}
	asked := model.Asked()[0].Messages
	if last := asked[len(asked)-1].Content; !strings.Contains(last, "drop IMG_") || !strings.Contains(last, "- IMG_1.JPG") {
		t.Errorf("the model was told: %s", last)
	}
	if ls(t, dir) != "IMG_1.JPG IMG_2.JPG" {
		t.Errorf("suggest renamed: %s", ls(t, dir))
	}

	_, out, _ = cli(t, dir, "", "suggest", "--print=cli", "--model", "stand-in", "drop IMG_", "sub/IMG_9.JPG")
	if strings.TrimSpace(out) != "brr --remove-prefix IMG_ --extension lower" {
		t.Errorf("as a command: %s", out)
	}
	asked = model.Asked()[1].Messages
	if last := asked[len(asked)-1].Content; !strings.Contains(last, "- IMG_9.JPG") || strings.Contains(last, "sub/") {
		t.Errorf("the model was told: %s", last)
	}
	if _, out, _ = cli(t, dir, "", "suggest", "--print", "json", "drop IMG_"); !strings.Contains(out, `"type": "remove_prefix"`) {
		t.Errorf("as JSON: %s", out)
	}

	// What it prints is a config file like any other.
	_, config, _ := cli(t, dir, "", "suggest", "drop IMG_")
	file := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(file, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut = cli(t, dir, "", "-c", file, "--in", ".", "--apply"); code != exitOK || ls(t, dir) != "1.jpg 2.jpg" {
		t.Errorf("run from the config: code %d, %s\n%s\n%s", code, ls(t, dir), out, errOut)
	}
}

func TestSuggestRefusals(t *testing.T) {
	dir := folder(t)
	waiting := &ai.Scripted{ID: "big", Name: "Big", Download: &ai.Download{Bytes: 1_107_409_472}}
	standIn(t, waiting)

	code, out, _ := cli(t, dir, "", "suggest", "--models")
	if code != exitOK || !strings.Contains(out, "big") || !strings.Contains(out, "not downloaded (1.1 GB)") {
		t.Errorf("the models: code %d, %s", code, out)
	}
	for _, c := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"suggest"}, exitUsage, "say what the names should become"},
		{[]string{"suggest", "--print", "xml", "x"}, exitUsage, "--print takes"},
		{[]string{"suggest", "--model"}, exitUsage, "--model needs a value"},
		{[]string{"suggest", "--apply", "x"}, exitUsage, "unknown option --apply"},
		{[]string{"suggest", "--model", "nobody", "x"}, exitUsage, "no model called nobody"},
		{[]string{"suggest", "x"}, exitFailed, "no model is ready"},
		{[]string{"suggest", "--model", "big", "x"}, exitFailed, "Big is not downloaded"},
	} {
		if code, out, errOut := cli(t, dir, "", c.args...); code != c.code || !strings.Contains(errOut, c.says) || out != "" {
			t.Errorf("%v: code %d, %q, %q", c.args, code, out, errOut)
		}
	}
	// This program downloads nothing.
	if waiting.Status().State != ai.NeedsDownload {
		t.Error("suggest fetched a model")
	}

	standIn(t, &ai.Scripted{ID: "odd", Name: "Odd", Answers: []string{"no rules here"}})
	if code, out, errOut := cli(t, dir, "", "suggest", "x"); code != exitFailed || !strings.Contains(errOut, "could not be used") || out != "" {
		t.Errorf("an answer that is no rules: code %d, %q, %q", code, out, errOut)
	}
}
