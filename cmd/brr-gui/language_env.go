package main

import "strings"

// languagesOf reads the languages of a user from the environment, as the
// programs of a Linux system do. env is os.Getenv, or a test's own.
func languagesOf(env func(string) string) []string {
	locale := ""
	// The first of the three that is set names the locale.
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := env(name); value != "" {
			locale = tagOf(value)
			break
		}
	}
	if locale == "" {
		return nil // the C locale: LANGUAGE does not count there
	}
	var out []string
	for _, entry := range strings.Split(env("LANGUAGE"), ":") {
		if tag := tagOf(entry); tag != "" {
			out = append(out, tag)
		}
	}
	return append(out, locale)
}

// tagOf makes a tag of a locale: "pt-BR" of "pt_BR.UTF-8@euro". C and
// POSIX name no language.
func tagOf(locale string) string {
	tag, _, _ := strings.Cut(locale, ".")
	tag, _, _ = strings.Cut(tag, "@")
	if tag == "" || tag == "C" || tag == "POSIX" {
		return ""
	}
	return strings.ReplaceAll(tag, "_", "-")
}
