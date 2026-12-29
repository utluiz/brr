package main

import (
	"slices"
	"testing"
)

func TestTheLanguagesOfTheEnvironment(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"nothing is set", nil, nil},
		{"the locale alone", map[string]string{"LANG": "pt_BR.UTF-8"}, []string{"pt-BR"}},
		{"a locale with a variant", map[string]string{"LANG": "es_ES.UTF-8@euro"}, []string{"es-ES"}},
		{"LC_ALL comes before LANG", map[string]string{"LC_ALL": "es_MX.UTF-8", "LANG": "pt_BR.UTF-8"}, []string{"es-MX"}},
		{"LC_MESSAGES comes before LANG", map[string]string{"LC_MESSAGES": "es_AR", "LANG": "pt_BR.UTF-8"}, []string{"es-AR"}},
		{"the list of a desktop comes first", map[string]string{"LANGUAGE": "pt_BR:pt:en", "LANG": "en_US.UTF-8"}, []string{"pt-BR", "pt", "en", "en-US"}},
		{"an empty entry of the list is passed over", map[string]string{"LANGUAGE": ":es", "LANG": "en_GB.UTF-8"}, []string{"es", "en-GB"}},
		{"the C locale has no language, whatever the list says", map[string]string{"LANGUAGE": "pt_BR", "LANG": "C.UTF-8"}, nil},
		{"the C locale of LC_ALL wins over LANG", map[string]string{"LC_ALL": "POSIX", "LANG": "pt_BR.UTF-8"}, nil},
	} {
		if got := languagesOf(func(name string) string { return c.env[name] }); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
