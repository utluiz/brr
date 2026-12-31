package gui

import (
	"net/http"
	"path/filepath"

	"brr/core"
)

// What a file says about itself inside, for the entry of a file's context
// menu that shows it: the tags of a song, what a camera wrote in a photo,
// the title of a document. They are the values that the tokens read.

// FileTags is what the window lists of one file.
type FileTags struct {
	// Name is the name of the file.
	Name string `json:"name"`
	// Groups hold the tags that were read, under the headings of the list
	// of tokens. A file that says nothing of the kind has none.
	Groups []TagGroup `json:"groups"`
}

// TagGroup is the tags of one kind, such as those of a song.
type TagGroup struct {
	Title string    `json:"title"`
	Tags  []FileTag `json:"tags"`
}

// FileTag is one tag of a file.
type FileTag struct {
	// Label names the tag in a word or two, and Help in a sentence.
	Label string `json:"label"`
	Help  string `json:"help"`
	// Token is the token that reads the tag in a rule, without its braces.
	Token string `json:"token"`
	Value string `json:"value"`
}

// selectedFile gives the one item that is selected, when it is a file.
func (a *App) selectedFile() (string, bool) {
	path, count := "", 0
	for i := range a.plan.Items {
		if it := &a.plan.Items[i]; a.input.Selected != nil && a.input.Selected[it.Source] {
			if count++; it.IsDir {
				return "", false
			}
			path = filepath.Join(it.Dir, it.From)
		}
	}
	return path, count == 1
}

// fileTags reads the tags of the selected file.
func (a *App) fileTags() (any, int) {
	path, ok := a.selectedFile()
	if !ok {
		return fail(say("session.tags.one_file", "Select one file to see its tags", "Answer when the tags of a file are asked for and the selection is not one file.")), http.StatusConflict
	}
	read, err := core.FileTags(path)
	if err != nil {
		return fail(say("session.tags.unreadable", "The file cannot be read: {reason}", "Shown in place of the tags of a file that cannot be opened; {reason} is the system's reason, in English.", "reason", err)), http.StatusUnprocessableEntity
	}
	out := FileTags{Name: filepath.Base(path), Groups: []TagGroup{}}
	for _, tag := range read {
		title := phrase(tokenGroup(tag.Token.Group))
		if n := len(out.Groups); n == 0 || out.Groups[n-1].Title != title {
			out.Groups = append(out.Groups, TagGroup{Title: title})
		}
		group := &out.Groups[len(out.Groups)-1]
		group.Tags = append(group.Tags, FileTag{Label: phrase(tokenLabel(tag.Token)), Help: phrase(tokenHelp(tag.Token)), Token: tag.Token.Name, Value: tag.Value})
	}
	return out, 0
}
