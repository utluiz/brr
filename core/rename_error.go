package core

// osLinkError keeps the two names with a system error, like os.LinkError,
// while letting errors.Is see the cause.
type osLinkError struct {
	from, to string
	err      error
}

func (e *osLinkError) Error() string { return "rename " + e.from + " " + e.to + ": " + e.err.Error() }
func (e *osLinkError) Unwrap() error { return e.err }
