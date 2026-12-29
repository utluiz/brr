package main

import (
	"testing"
	"time"
)

// The About screen says when the program was built as an ISO timestamp in UTC.
func TestAboutSaysWhenInUTC(t *testing.T) {
	defer func(was string) { built = was }(built)

	// Not stamped, as under `go test`: the time its file was written.
	built = ""
	got := about().Built
	when, err := time.Parse("2006-01-02T15:04:05Z", got)
	if err != nil || time.Since(when) < 0 || time.Since(when) > 24*time.Hour {
		t.Errorf("an unstamped program says %q (%v); want the time of its file, in UTC", got, err)
	}

	// Stamped by the build: as the build wrote it.
	built = "2026-12-28T14:03:07Z"
	if got := about().Built; got != built {
		t.Errorf("a stamped program says %q, want %q", got, built)
	}
}
