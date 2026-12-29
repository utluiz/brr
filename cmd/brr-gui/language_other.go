//go:build !darwin && !windows

package main

import "os"

// systemLanguages returns the languages of the environment, the first one
// first, as tags such as "pt-BR": LANG=pt_BR.UTF-8 says so. LANGUAGE, the
// list a Linux desktop writes of the languages a user chose, comes before
// it, as it does for the system's own programs.
func systemLanguages() []string {
	return languagesOf(os.Getenv)
}
