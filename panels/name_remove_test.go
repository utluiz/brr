package panels

import (
	"testing"

	"brr/core"
)

// Name: Remove followed by another panel must keep the extension where it is.
func TestNameRemoveKeepsTheExtension(t *testing.T) {
	for _, c := range []struct {
		label string
		set   func(s *State)
		want  string
	}{
		{"numbering suffix", func(s *State) { s.Name.Mode = "remove"; s.Numbering.Mode = "suffix" }, "1.jpg"},
		{"numbering prefix", func(s *State) { s.Name.Mode = "remove"; s.Numbering.Mode = "prefix" }, "1.jpg"},
		{"add suffix, numbering suffix", func(s *State) { s.Name.Mode = "remove"; s.Add.Suffix = "photo"; s.Numbering.Mode = "suffix" }, "photo_1.jpg"},
		{"numbering suffix, extension upper", func(s *State) { s.Name.Mode = "remove"; s.Numbering.Mode = "suffix"; s.Extension.Mode = "upper" }, "1.JPG"},
	} {
		s := Default()
		c.set(&s)
		p, _, invalid := ToChain(s)
		chain, ps := core.Compile(p)
		if core.HasErrors(ps) || len(invalid) > 0 {
			t.Fatalf("%s: %v %v", c.label, ps, invalid)
		}
		plan := chain.Preview(core.Input{Files: []core.FileEntry{{Dir: "/d", Name: "IMG_1.jpg"}, {Dir: "/d", Name: "IMG_2.jpg"}}})
		if got := plan.Items[0].To; got != c.want {
			t.Errorf("%s: got %q, want %q", c.label, got, c.want)
		}
	}
}
