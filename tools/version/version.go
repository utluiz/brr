// Package version reads the number a release carries and counts to the
// next one. A number is 1.2.3, or 1.2.3-rc.1 for a release candidate: what
// follows the hyphen says that the release 1.2.3 is still to come.
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Number is the number of a release.
type Number struct {
	Major, Minor, Patch int
	// Pre is what follows the hyphen, such as rc.1. A release that is not
	// a candidate has none.
	Pre string
}

// form is the number as Semantic Versioning writes it, without the build
// part that may follow a plus sign.
var form = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*))?$`)

// Parse reads a number as the VERSION file holds it.
func Parse(text string) (Number, error) {
	wrong := fmt.Errorf("%q is not a version number: it must look like 1.2.3, or 1.2.3-rc.1 for a release candidate", strings.TrimSpace(text))
	m := form.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return Number{}, wrong
	}
	var n Number
	for i, part := range []*int{&n.Major, &n.Minor, &n.Patch} {
		value, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Number{}, wrong
		}
		*part = value
	}
	n.Pre = m[4]
	return n, nil
}

// String writes the number as Parse reads it.
func (n Number) String() string {
	if n.Pre == "" {
		return n.Release()
	}
	return n.Release() + "-" + n.Pre
}

// Release is the number without what follows the hyphen: for a candidate,
// the release it leads to.
func (n Number) Release() string {
	return fmt.Sprintf("%d.%d.%d", n.Major, n.Minor, n.Patch)
}

// Candidate reports whether the number is of a release candidate.
func (n Number) Candidate() bool { return n.Pre != "" }

// Debian is the number as a Debian package carries it. There a tilde
// sorts before everything, so 1.2.3~rc.1 is older than 1.2.3. What follows
// a hyphen is read as the number of a repackaging, which is newer.
func (n Number) Debian() string {
	if n.Pre == "" {
		return n.Release()
	}
	return n.Release() + "~" + n.Pre
}

// Next counts one part of the number up: "patch", "minor" or "major".
// "keep" leaves the number as it is.
//
// From a candidate the next number is the release it leads to, where that
// release is a step of the part asked for: 1.2.0-rc.1 gives 1.2.0 for
// patch and for minor, and 2.0.0 for major.
func (n Number) Next(part string) (Number, error) {
	release := Number{Major: n.Major, Minor: n.Minor, Patch: n.Patch}
	switch part {
	case "keep":
		return n, nil
	case "patch":
		if n.Candidate() {
			return release, nil
		}
		return Number{Major: n.Major, Minor: n.Minor, Patch: n.Patch + 1}, nil
	case "minor":
		if n.Candidate() && n.Patch == 0 {
			return release, nil
		}
		return Number{Major: n.Major, Minor: n.Minor + 1}, nil
	case "major":
		if n.Candidate() && n.Minor == 0 && n.Patch == 0 {
			return release, nil
		}
		return Number{Major: n.Major + 1}, nil
	}
	return Number{}, fmt.Errorf("%q is not a part of a version number: it must be patch, minor, major or keep", part)
}

// Wanted is the number that follows n: want names the part to count up,
// as Next takes it, or is the number itself, with or without a v before it.
func (n Number) Wanted(want string) (Number, error) {
	want = strings.TrimSpace(want)
	switch want {
	case "patch", "minor", "major", "keep":
		return n.Next(want)
	}
	number, err := Parse(strings.TrimPrefix(want, "v"))
	if err != nil {
		return Number{}, fmt.Errorf("%q is neither patch, minor, major or keep, nor a version number such as 1.2.3 or 1.2.3-rc.1", want)
	}
	return number, nil
}
