package ai

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Fetcher gets a file from an address: its contents, and its size if the
// other side says it (or -1). The window passes one that speaks HTTPS.
// The command line passes none: it uses what is already downloaded.
type Fetcher func(ctx context.Context, url string) (body io.ReadCloser, size int64, err error)

// download fetches a file to path and checks it. What arrives goes to a
// file beside it first, so a download that stops halfway, or one with
// another checksum, never stands where the real file is looked for.
func download(ctx context.Context, fetch Fetcher, f File, path string, progress func(n int64)) error {
	if fetch == nil {
		return errors.New("This program does not download. Open the window, choose the model there, and it will ask.")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, _, err := fetch(ctx, f.Address())
	if err != nil {
		return fmt.Errorf("%s could not be downloaded: %w", f.Name, err)
	}
	defer body.Close()
	part := path + ".part"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	sum := sha256.New()
	// One byte more than expected is enough to know the file is another.
	_, err = io.Copy(io.MultiWriter(out, sum, counter(progress)), io.LimitReader(&cancellable{ctx, body}, f.Bytes+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		if got := hex.EncodeToString(sum.Sum(nil)); got != f.SHA256 {
			err = fmt.Errorf("%s is not the file that was expected (its checksum is %s…), so it was deleted", f.Name, got[:12])
		}
	} else if ctx.Err() != nil {
		err = ctx.Err()
	} else {
		err = fmt.Errorf("%s could not be downloaded: %w", f.Name, err)
	}
	if err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, path)
}

// counter tells progress how many bytes went by.
type counter func(n int64)

func (c counter) Write(p []byte) (int, error) {
	if c != nil {
		c(int64(len(p)))
	}
	return len(p), nil
}

// cancellable stops reading when its context ends, between two reads.
type cancellable struct {
	ctx context.Context
	r   io.Reader
}

func (c *cancellable) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// maxUnpacked bounds what an archive may unpack to. The helper is 60 to
// 75 MB; an archive that claims far more is not the helper.
const maxUnpacked = 400 << 20

// unpack extracts a .tar.gz or a .zip into a folder. Nothing lands
// outside the folder: an entry with a path that leaves it, or a link that
// points out of it, stops the unpacking.
func unpack(archive, into string) error {
	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}
	if strings.HasSuffix(archive, ".zip") {
		return unzip(archive, into)
	}
	return untar(archive, into)
}

// inside is where an entry of an archive goes, if that is in the folder.
func inside(into, name string) (string, error) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("the archive holds %q, which is not inside it", name)
	}
	return filepath.Join(into, name), nil
}

func untar(archive, into string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	zipped, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	var total int64
	for entries := tar.NewReader(zipped); ; {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		path, err := inside(into, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if total += header.Size; total > maxUnpacked {
				return errors.New("the archive is larger than the helper can be")
			}
			if err := write(path, entries, header.Size, header.FileInfo().Mode()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// A library under its short name: libllama.dylib → libllama.1.dylib.
			target := filepath.FromSlash(header.Linkname)
			if !filepath.IsLocal(filepath.Join(filepath.Dir(filepath.FromSlash(header.Name)), target)) || filepath.IsAbs(target) {
				return fmt.Errorf("the archive holds a link out of it: %q", header.Name)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(target, path); err != nil {
				return err
			}
		default:
			// Nothing else belongs in the helper's archive.
		}
	}
}

func unzip(archive, into string) error {
	entries, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer entries.Close()
	var total int64
	for _, entry := range entries.File {
		path, err := inside(into, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			continue
		}
		// Compared before it is counted: a size past what int64 holds would
		// count as a negative one, and let the rest of the archive through.
		size := entry.UncompressedSize64
		if size > maxUnpacked || total+int64(size) > maxUnpacked {
			return errors.New("the archive is larger than the helper can be")
		}
		total += int64(size)
		from, err := entry.Open()
		if err != nil {
			return err
		}
		err = write(path, from, int64(size), 0o755)
		from.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// write makes one file of an archive. Programs keep their right to run.
func write(path string, from io.Reader, size int64, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(from, size))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
