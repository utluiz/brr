//go:build !darwin && !windows && !linux

package launch

func start(self, path string) error { return ErrUnsupported }
