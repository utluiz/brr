package version

import "testing"

func TestANumberIsReadAndWritten(t *testing.T) {
	for _, c := range []struct {
		text string
		want Number
	}{
		{"0.1.0", Number{Minor: 1}},
		{" 1.2.3\n", Number{Major: 1, Minor: 2, Patch: 3}}, // as a file holds it
		{"10.20.30", Number{Major: 10, Minor: 20, Patch: 30}},
		{"1.2.0-rc.1", Number{Major: 1, Minor: 2, Pre: "rc.1"}},
		{"2.0.0-beta", Number{Major: 2, Pre: "beta"}},
		{"1.0.0-alpha.0.9", Number{Major: 1, Pre: "alpha.0.9"}},
	} {
		got, err := Parse(c.text)
		if err != nil || got != c.want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", c.text, got, err, c.want)
			continue
		}
		if again, err := Parse(got.String()); err != nil || again != got {
			t.Errorf("%q is written %q, which reads as %+v, %v", c.text, got.String(), again, err)
		}
	}
	for _, text := range []string{"", "1", "1.2", "1.2.3.4", "v1.2.3", "01.2.3", "1.2.3-", "1.2.3-rc..1", "1.2.3-rc_1", "1.2.3+build", "1.2.x", "-1.2.3", "1.2.3 rc", "99999999999999999999.0.0"} {
		if got, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", text, got)
		}
	}
}

func TestTheNextNumber(t *testing.T) {
	for _, c := range []struct{ from, part, want string }{
		{"1.2.3", "keep", "1.2.3"},
		{"1.2.3", "patch", "1.2.4"},
		{"1.2.3", "minor", "1.3.0"},
		{"1.2.3", "major", "2.0.0"},
		{"0.9.9", "patch", "0.9.10"},
		// A candidate leads to its release.
		{"1.2.0-rc.1", "keep", "1.2.0-rc.1"},
		{"1.2.0-rc.1", "patch", "1.2.0"},
		{"1.2.0-rc.1", "minor", "1.2.0"},
		{"1.2.0-rc.1", "major", "2.0.0"},
		{"2.0.0-rc.2", "patch", "2.0.0"},
		{"2.0.0-rc.2", "minor", "2.0.0"},
		{"2.0.0-rc.2", "major", "2.0.0"},
		{"1.2.3-rc.1", "patch", "1.2.3"},
		{"1.2.3-rc.1", "minor", "1.3.0"},
		{"1.2.3-rc.1", "major", "2.0.0"},
	} {
		from, err := Parse(c.from)
		if err != nil {
			t.Fatal(err)
		}
		got, err := from.Next(c.part)
		if err != nil || got.String() != c.want {
			t.Errorf("%s, %s: got %s, %v; want %s", c.from, c.part, got, err, c.want)
		}
	}
	if got, err := (Number{Major: 1}).Next("build"); err == nil {
		t.Errorf("Next(build) = %s, want an error", got)
	}
}

func TestTheNumberThatIsWanted(t *testing.T) {
	from := Number{Major: 1, Minor: 2, Patch: 3}
	for _, c := range []struct{ want, number string }{
		{"patch", "1.2.4"},
		{" minor\n", "1.3.0"},
		{"major", "2.0.0"},
		{"keep", "1.2.3"},
		{"1.3.0-rc.1", "1.3.0-rc.1"},
		{"v1.3.0-rc.2", "1.3.0-rc.2"},
		{" 4.0.0 ", "4.0.0"},
		{"1.0.0", "1.0.0"}, // an older number is the caller's business
	} {
		got, err := from.Wanted(c.want)
		if err != nil || got.String() != c.number {
			t.Errorf("Wanted(%q) = %s, %v; want %s", c.want, got, err, c.number)
		}
	}
	for _, want := range []string{"", "Patch", "next", "1.3", "rc.1", "vv1.2.3"} {
		if got, err := from.Wanted(want); err == nil {
			t.Errorf("Wanted(%q) = %s, want an error", want, got)
		}
	}
}

func TestACandidateIsOlderThanItsReleaseOnDebian(t *testing.T) {
	for text, want := range map[string]string{"1.2.3": "1.2.3", "1.2.3-rc.1": "1.2.3~rc.1"} {
		number, err := Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := number.Debian(); got != want {
			t.Errorf("%s on Debian: %s, want %s", text, got, want)
		}
		if got := number.Candidate(); got != (text != number.Release()) {
			t.Errorf("%s a candidate: %v", text, got)
		}
	}
}
