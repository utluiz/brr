package core

// Version is the protocol version this build reads and writes.
const Version = 1

// Protocol is the data model: a chain of actions plus optional selection
// rules. GUI state, CLI flags and config files are notations for it.
type Protocol struct {
	Version int
	Select  *Select
	// OrderBy sorts the files before they are renamed, which decides the
	// numbers a counter gives. Empty keeps the order they were given in.
	OrderBy string
	// GroupByStem gives files that share a name and differ only in their
	// extension (a.jpg, a.xmp) the same new name.
	GroupByStem bool
	Actions     []Step
}

// orderKeys are the values of OrderBy. A leading "-" reverses the order.
var orderKeys = []string{"name", "-name", "modified", "-modified", "created", "-created", "size", "-size"}

// Step is one action in the chain, with the attributes every action has.
type Step struct {
	// Enabled false keeps the step in the chain but skips it.
	Enabled bool
	// Target is the part of the name the action edits.
	Target Target
	// OnlyIf is a regex. Files whose name does not match skip the step.
	OnlyIf string
	// Within is a regex. The step edits only the text it matches.
	Within string
	Action Action
}

// NewStep returns an enabled step with the default target.
func NewStep(a Action) Step {
	return Step{Enabled: true, Target: TargetName, Action: a}
}

// Target is the part of a file name an action edits.
type Target string

const (
	TargetName      Target = "name"      // the name without its extension
	TargetExtension Target = "extension" // the text after the last dot
	TargetFull      Target = "full"      // the whole name
)

var targets = []string{string(TargetName), string(TargetExtension), string(TargetFull)}

// Select says which of the offered items the chain applies to.
type Select struct {
	// Include and Exclude are name masks: * and ?, several joined by ";".
	Include string
	Exclude string
	// Kind is "files", "folders" or "both".
	Kind string
	// Hidden includes hidden items found while listing a folder.
	Hidden bool
	// Recursive also lists subfolders.
	Recursive bool
}

const (
	KindFiles   = "files"
	KindFolders = "folders"
	KindBoth    = "both"
)

var selectKinds = []string{KindBoth, KindFiles, KindFolders}

func (s *Select) isZero() bool {
	return s == nil || (s.Include == "" && s.Exclude == "" && (s.Kind == "" || s.Kind == KindBoth) && !s.Hidden && !s.Recursive)
}
