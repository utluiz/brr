package core

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
)

// The real attribute, on the one system that has it.
func TestScanReadsTheWindowsHiddenAttribute(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a.txt", "secret.txt")
	path, err := syscall.UTF16PtrFromString(filepath.Join(dir, "secret.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(path, syscall.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
	if len(ps) > 0 || len(in.Files) != 1 || in.Files[0].Name != "a.txt" {
		t.Errorf("listed %+v, problems %v", in.Files, ps)
	}
	in, _ = Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Hidden: true}})
	if len(in.Files) != 2 {
		t.Errorf("with hidden items: %d listed, want 2", len(in.Files))
	}
}
