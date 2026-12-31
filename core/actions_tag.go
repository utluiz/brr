package core

import "github.com/dlclark/regexp2"

// A step of this file writes into a file and leaves its name alone.

func init() {
	Register("Write a text into a tag of the file", func() Action { return &SetTag{} })
}

// SetTag writes a text into one tag of a file. The text is made of the
// tokens that every text field reads, so a tag is filled from the name,
// from the folder, from a counter or from another tag. With match, the
// text is taken out of the name as the steps before left it.
type SetTag struct {
	Field string `ren:"field,primary,required" enum:"audio.title,audio.artist,audio.album,audio.album_artist,audio.composer,audio.genre,audio.year,audio.track,audio.disc,audio.bpm" help:"The tag to write, named as the token that reads it"`
	Text  string `ren:"text,tokens" help:"What to write; with match, $1 is a group of it. Empty takes the tag away"`
	Match string `ren:"match,regex" help:"Regular expression on the name as the steps before left it: the tag is written where it matches"`
}

func (a *SetTag) Type() string { return "set_tag" }

// reads says that the tags are read first: the preview shows what a tag
// held, and a value that is there already is not written again.
func (a *SetTag) reads() []string { return []string{"audio"} }

func (a *SetTag) Compile() (Transform, []Problem) {
	text, ps := parseTemplate("text", a.Text, a.Match != "")
	var re *regexp2.Regexp
	if a.Match != "" {
		var err error
		if re, err = compileRegex(a.Match, false); err != nil {
			return nil, append(ps, regexProblem("match", err))
		}
		ps = append(ps, checkGroupRefs("text", text, re)...)
	}
	if len(ps) > 0 {
		return nil, ps
	}
	field := a.Field
	return func(name string, ctx *FileCtx) (string, error) {
		var found groups
		if re != nil {
			m, err := re.FindStringMatch(name)
			if err != nil || m == nil {
				return name, err
			}
			found = matchGroups{m}
		}
		// A tag takes any text: what a token gives is not made fit for a name.
		ctx.raw = true
		value, err := text.write(ctx, found, nil)
		ctx.raw = false
		if err != nil {
			return name, err
		}
		ctx.writeTag(field, value)
		return name, nil
	}, nil
}
