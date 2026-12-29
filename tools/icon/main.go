// Command icon turns the artwork in assets/icon/ into every icon file the
// app needs. Run it from the top folder after the artwork changes:
//
//	mise run icons                        (go run ./tools/icon)
//	go run ./tools/icon -check [EXE...]   fail if the files are older than the
//	                                      artwork, or a Windows program has no icon
//
// The artwork is icon.svg: square, drawn edge to edge, with nothing loaded
// from other files. An icon-small.svg beside it, if there, is used for
// 32 px and less. From them it writes:
//
//	assets/icon/generated/macos/AppIcon.icns   into the app bundle
//	assets/icon/generated/windows/app.ico
//	assets/icon/generated/linux/hicolor/       PNGs and the SVG, laid out as Linux wants them
//	assets/icon/generated/preview.png          every size on light and on dark
//	cmd/brr-gui/appicon_darwin.png             Dock icon of a run outside the bundle
//	gui/frontend/logo.svg                      the artwork itself, for the About screen
//	cmd/*/rsrc_windows_*.syso                  the icon `go build` links into the Windows programs
//
// macOS does not pad icons, so there the artwork is scaled into Apple's grid
// over a soft shadow. Windows and Linux get it edge to edge. The drawing is
// done by resvg, which mise installs. See docs/reference/tooling.md#icons.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"

	"brr/core"
)

const (
	artDir    = "assets/icon"
	outDir    = artDir + "/generated"
	smallUpTo = 32 // icon-small.svg is for this many pixels and less
	logoPath  = "gui/frontend/logo.svg"
)

var (
	// 16 to 512 points, at 1x and 2x.
	macSizes = []int{16, 32, 64, 128, 256, 512, 1024}
	// What Windows asks for at 100 to 250 % scaling, and 256 for large views.
	windowsSizes = []int{16, 20, 24, 32, 40, 48, 64, 256}
	linuxSizes   = []int{16, 22, 24, 32, 48, 64, 128, 256, 512}
	// The app comes first: its folder also gets the Dock icon.
	programs = []string{"cmd/brr-gui", "cmd/brr"}
	archs    = map[string]winres.Arch{"amd64": winres.ArchAMD64, "arm64": winres.ArchARM64}
)

func main() {
	check := flag.Bool("check", false, "build nothing: fail if the icon files are older than the artwork, or a Windows program given as argument does not carry the icon")
	flag.Parse()
	var err error
	switch {
	case *check:
		if err = verify(".", flag.Args()); err == nil {
			fmt.Printf("icons: built from the artwork as it is; %d Windows programs carry all %d sizes\n", flag.NArg(), len(windowsSizes))
		}
	case flag.NArg() > 0:
		err = errors.New("programs are only for -check")
	default:
		var written []string
		if written, err = build("."); err == nil {
			fmt.Println(strings.Join(written, "\n"))
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "icon:", err)
		os.Exit(1)
	}
}

// rasterise draws an SVG as a square picture. A variable, so the tests need no resvg.
var rasterise = func(svg []byte, pixels int) (*image.NRGBA, error) {
	// Only the width is given: the height then follows the artwork's shape,
	// which shows artwork that is not square instead of stretching it.
	cmd := exec.Command("resvg", "-w", strconv.Itoa(pixels), "-", "-c")
	cmd.Stdin = bytes.NewReader(svg)
	var complaint bytes.Buffer
	cmd.Stderr = &complaint
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("resvg is not installed: run `mise install`, then `mise run icons`")
	}
	if err != nil {
		return nil, fmt.Errorf("resvg: %w: %s", err, bytes.TrimSpace(complaint.Bytes()))
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		return nil, fmt.Errorf("resvg: %w", err)
	}
	if got := img.Bounds().Size(); got.X != pixels || got.Y != pixels {
		return nil, fmt.Errorf("the artwork is not square: it came out %d×%d", got.X, got.Y)
	}
	return toNRGBA(img), nil
}

// forMac puts artwork into Apple's grid: an 824 px body in the middle of a
// 1024 px canvas, over a soft shadow.
func forMac(svg []byte) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">` +
		`<filter id="shadow" x="-20%" y="-20%" width="140%" height="140%">` +
		`<feDropShadow dx="0" dy="10" stdDeviation="10" flood-color="#000" flood-opacity="0.3"/></filter>` +
		`<image filter="url(#shadow)" x="100" y="100" width="824" height="824" href="data:image/svg+xml;base64,` +
		base64.StdEncoding.EncodeToString(svg) + `"/></svg>`)
}

// build writes every icon file under root, the repository's top folder,
// and returns their paths.
func build(root string) ([]string, error) {
	art, small, err := artwork(root)
	if err != nil {
		return nil, err
	}
	render := func(sizes []int, compose func([]byte) []byte) (map[int]*image.NRGBA, error) {
		pictures := map[int]*image.NRGBA{}
		for _, size := range sizes {
			svg := art
			if small != nil && size <= smallUpTo {
				svg = small
			}
			if pictures[size], err = rasterise(compose(svg), size); err != nil {
				return nil, err
			}
		}
		return pictures, nil
	}
	mac, err := render(macSizes, forMac)
	if err != nil {
		return nil, err
	}
	edge, err := render(merge(windowsSizes, linuxSizes), func(svg []byte) []byte { return svg })
	if err != nil {
		return nil, err
	}

	files := map[string][]byte{} // path under root → content
	if files[outDir+"/macos/AppIcon.icns"], err = writeICNS(mac); err != nil {
		return nil, err
	}
	if _, err := readICNS(files[outDir+"/macos/AppIcon.icns"]); err != nil {
		return nil, err
	}
	if files[programs[0]+"/appicon_darwin.png"], err = pngBytes(mac[512]); err != nil {
		return nil, err
	}
	var forWindows []*image.NRGBA
	for _, size := range windowsSizes {
		forWindows = append(forWindows, edge[size])
	}
	ico, err := writeICO(forWindows)
	if err != nil {
		return nil, err
	}
	files[outDir+"/windows/app.ico"] = ico
	for _, program := range programs {
		for arch, code := range archs {
			if files[program+"/rsrc_windows_"+arch+".syso"], err = writeSyso(ico, code); err != nil {
				return nil, err
			}
		}
	}
	// The name is the one a Linux package gives in its desktop entry.
	for _, size := range linuxSizes {
		path := fmt.Sprintf("%s/linux/hicolor/%dx%d/apps/%s.png", outDir, size, size, core.ProgramName)
		if files[path], err = pngBytes(edge[size]); err != nil {
			return nil, err
		}
	}
	files[outDir+"/linux/hicolor/scalable/apps/"+core.ProgramName+".svg"] = art
	// The pages show the artwork as it is: a web view draws it at any size.
	files[logoPath] = art
	if files[outDir+"/preview.png"], err = pngBytes(preview(mac, edge)); err != nil {
		return nil, err
	}
	files[outDir+"/artwork.sha256"] = stamp(art, small)

	// Start clean, so a file from an earlier layout or name does not linger.
	if err := os.RemoveAll(filepath.Join(root, outDir)); err != nil {
		return nil, err
	}
	written := slices.Sorted(maps.Keys(files))
	for _, path := range written {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, files[path], 0o644); err != nil {
			return nil, err
		}
	}
	return written, nil
}

// verify is the check before packaging: the files were built from the
// artwork as it is now, they hold every size, and each Windows program
// given carries the icon.
func verify(root string, exes []string) error {
	art, small, err := artwork(root)
	if err != nil {
		return err
	}
	const rebuild = ": run `mise run icons`"
	built, err := os.ReadFile(filepath.Join(root, outDir, "artwork.sha256"))
	if err != nil {
		return fmt.Errorf("the icon files are not built%s", rebuild)
	}
	if !bytes.Equal(built, stamp(art, small)) {
		return fmt.Errorf("the artwork in %s changed after the icon files were built%s", artDir, rebuild)
	}
	if logo, err := os.ReadFile(filepath.Join(root, logoPath)); err != nil || !bytes.Equal(logo, art) {
		return fmt.Errorf("%s is not the artwork%s", logoPath, rebuild)
	}
	icns, err := os.ReadFile(filepath.Join(root, outDir, "macos/AppIcon.icns"))
	if err != nil {
		return fmt.Errorf("%w%s", err, rebuild)
	}
	pictures, err := readICNS(icns)
	if err != nil {
		return err
	}
	for _, kind := range icnsKinds {
		if pictures[kind.code] == nil {
			return fmt.Errorf("AppIcon.icns has no %s (%d px)%s", kind.code, kind.pixels, rebuild)
		}
	}
	for _, exe := range exes {
		file, err := os.Open(exe)
		if err != nil {
			return fmt.Errorf("%w (run `mise run build` first)", err)
		}
		carried, err := programIcon(file)
		file.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", exe, err)
		}
		var sizes []int
		for _, picture := range carried {
			sizes = append(sizes, picture.Pixels)
		}
		slices.Sort(sizes)
		if !slices.Equal(sizes, windowsSizes) {
			return fmt.Errorf("%s carries an icon with sizes %v, not %v: run `mise run icons`, then build again", exe, sizes, windowsSizes)
		}
	}
	return nil
}

// artwork reads icon.svg and, if there is one, icon-small.svg.
func artwork(root string) (art, small []byte, err error) {
	if art, err = os.ReadFile(filepath.Join(root, artDir, "icon.svg")); err != nil {
		return nil, nil, fmt.Errorf("%w (run this from the repository's top folder)", err)
	}
	if small, err = os.ReadFile(filepath.Join(root, artDir, "icon-small.svg")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	return art, small, nil
}

// stamp records which artwork the files were built from.
func stamp(art, small []byte) []byte {
	var out strings.Builder
	fmt.Fprintf(&out, "%x  icon.svg\n", sha256.Sum256(art))
	if small != nil {
		fmt.Fprintf(&out, "%x  icon-small.svg\n", sha256.Sum256(small))
	}
	return []byte(out.String())
}

// merge returns the sizes of both lists, each once, smallest first.
func merge(a, b []int) []int {
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}

func pngBytes(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	err := encoder.Encode(&out, img)
	return out.Bytes(), err
}

// toNRGBA copies a picture into the one layout the packers read: plain
// (not premultiplied) red, green, blue, alpha, starting at 0,0.
func toNRGBA(img image.Image) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	if plain, ok := img.(*image.NRGBA); ok {
		// Byte for byte: going through draw would round the nearly clear pixels.
		for y := 0; y < out.Rect.Dy(); y++ {
			copy(out.Pix[y*out.Stride:(y+1)*out.Stride], plain.Pix[y*plain.Stride:])
		}
		return out
	}
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}
