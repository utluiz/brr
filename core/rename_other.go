//go:build !darwin && !linux && !windows

package core

// renameNoReplace renames a file and fails if the new name is taken.
func renameNoReplace(from, to string) error { return checkThenRename(from, to) }
