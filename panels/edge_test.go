package panels

import (
	"testing"

	"brr/core"
)

// Another editor writes the two plain jobs of a clean step by name; the
// panels write a bare step for them. Both are the same two checkboxes.
func TestCleanWithItsTwoJobsNamed(t *testing.T) {
	for _, command := range []string{"brr --clean --trim --collapse-spaces", "brr --clean"} {
		p, _, problems := core.FromCommandLine(command, core.Sh)
		if core.HasErrors(problems) {
			t.Fatal(problems)
		}
		state, ok := FromChain(p)
		if !ok || !state.Remove.Trim || !state.Remove.DoubleSpaces {
			t.Errorf("%s: read %v, trim %v, double spaces %v", command, ok, state.Remove.Trim, state.Remove.DoubleSpaces)
		}
	}
	// One job alone is still told from both.
	p, _, _ := core.FromCommandLine("brr --clean --trim", core.Sh)
	if state, ok := FromChain(p); !ok || !state.Remove.Trim || state.Remove.DoubleSpaces {
		t.Errorf("trim alone: read %v as %+v", ok, state.Remove)
	}
}
