//go:build unix

package core

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe never opens for reading until something writes to it: one named
// like a song must not hold up the preview.
func TestAPipeNamedLikeASongHasNoTags(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe.mp3")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip("no pipes here: ", err)
	}
	in, _ := Scan(context.Background(), ScanOptions{In: []string{dir}})
	chain := mustCompile(t, actions(`  - {type: template, text: "{audio.title}"}`))
	done := make(chan bool)
	go func() { chain.Prepare(context.Background(), &in); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the preview waits for the pipe")
		// Let the reader go, so that the test ends.
		if w, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	}
}
