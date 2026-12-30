//go:build !darwin

package platform

// CanReadText reports whether this system reads the text of pictures.
func CanReadText() bool { return false }

// ReadText reads the text printed in parts of a picture file.
func ReadText(path string, parts []Part, well bool) (Text, error) { return Text{}, ErrUnsupported }
