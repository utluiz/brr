//go:build !darwin && !linux

package core

import "os"

// fileID gives nothing here. Windows tells the number of a file only of
// one that is open, and a folder is listed without opening what is in it
// (scan.go): an item is known there by its kind, its size and its date.
func fileID(os.FileInfo) fileIdentity { return fileIdentity{} }
