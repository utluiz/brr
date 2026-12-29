//go:build windows

package main

import "golang.org/x/sys/windows"

// systemLanguages returns the languages the system shows its own windows
// in for this user, the first one first, as tags such as "pt-BR".
func systemLanguages() []string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return tags
}
