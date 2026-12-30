package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tc-hib/winres"
)

// must stops the test when a step of its setup fails.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// sample is a picture with clear corners, half-clear edges, flat areas and
// noise, so both kinds of run and the mask are exercised.
func sample(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := color.NRGBA{uint8(x * 255 / size), uint8(y * 255 / size), uint8((x*7 + y*13) % 256), 255}
			switch {
			case x+y < size/4:
				c = color.NRGBA{}
			case x == 0 || y == size-1:
				c.A = 100
			case y > size/2 && x > size/2:
				c = color.NRGBA{20, 40, 60, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func samples(sizes []int) map[int]*image.NRGBA {
	out := map[int]*image.NRGBA{}
	for _, size := range sizes {
		out[size] = sample(size)
	}
	return out
}

func same(t *testing.T, what string, got, want *image.NRGBA) {
	t.Helper()
	if got == nil || got.Bounds() != want.Bounds() || !bytes.Equal(got.Pix, want.Pix) {
		t.Errorf("%s: the picture read back is not the one written", what)
	}
}

func TestRunsPackAndUnpack(t *testing.T) {
	for _, plane := range [][]byte{
		bytes.Repeat([]byte{7}, 16*16),                        // one value: runs of 130 and a rest
		[]byte(strings.Repeat("ab", 128)),                     // no runs at all: literals of 128
		append(bytes.Repeat([]byte{1, 2}, 100), 9),            // an odd byte at the end
		append([]byte{5, 5}, bytes.Repeat([]byte{0}, 254)...), // two alike are not a run
	} {
		img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for i, v := range plane {
			img.Pix[i*4], img.Pix[i*4+3] = v, 255-v
		}
		back, err := unpackARGB(packARGB(img), 16)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "ARGB", back, img)
	}
	if _, err := unpackARGB([]byte("ARGB\xff\x00"), 16); err == nil {
		t.Error("a picture cut short was accepted")
	}
}

func TestICNS(t *testing.T) {
	pictures := samples(macSizes)
	data, err := writeICNS(pictures)
	if err != nil {
		t.Fatal(err)
	}
	back, err := readICNS(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range icnsKinds {
		same(t, kind.code, back[kind.code], pictures[kind.pixels])
	}
	if len(back) != 10 {
		t.Errorf("%d pictures, want 16 to 512 points at 1x and 2x: 10", len(back))
	}
	if _, err := writeICNS(samples([]int{16, 32})); err == nil {
		t.Error("an icon with sizes missing was written")
	}
	if _, err := readICNS(data[:len(data)-1]); err == nil {
		t.Error("a file cut short was read")
	}
}

// alike reports whether two pictures are alike. Apple's tools go through
// premultiplied colour, which moves a half-clear pixel by one step; and
// taking a picture back out of an .icns they brighten those pixels, their
// own included, so there only solid and clear pixels are compared.
func alike(got, want *image.NRGBA, solidOnly bool) bool {
	if got == nil || got.Bounds() != want.Bounds() {
		return false
	}
	for i := 0; i < len(want.Pix); i += 4 {
		alpha := want.Pix[i+3]
		if got.Pix[i+3] != alpha {
			return false
		}
		if solidOnly && alpha != 0 && alpha != 255 {
			continue
		}
		for c := 0; c < 3; c++ {
			if d := int(got.Pix[i+c]) - int(want.Pix[i+c]); d < -1 || d > 1 {
				return false
			}
		}
	}
	return true
}

// Apple's own tool has to agree, both ways.
func TestICNSAgainstIconutil(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("iconutil is part of macOS")
	}
	pictures := samples(macSizes)
	dir := t.TempDir()
	iconutil := func(to, out, in string) error {
		if msg, err := exec.Command("iconutil", "-c", to, "-o", filepath.Join(dir, out), filepath.Join(dir, in)).CombinedOutput(); err != nil {
			return fmt.Errorf("%w %s", err, msg)
		}
		return nil
	}

	// Ours, taken apart by iconutil.
	ours, err := writeICNS(pictures)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ours.icns"), ours, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := iconutil("iconset", "ours.iconset", "ours.icns"); err != nil {
		t.Fatalf("iconutil does not read our file: %v", err)
	}
	for _, kind := range icnsKinds {
		file, err := os.Open(filepath.Join(dir, "ours.iconset", kind.file))
		if err != nil {
			t.Errorf("iconutil found no %s in our file: %v", kind.file, err)
			continue
		}
		decoded, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !alike(toNRGBA(decoded), pictures[kind.pixels], kind.argb) {
			t.Errorf("iconutil reads another picture from our %s (%s)", kind.code, kind.file)
		}
	}

	// Apple's, read by us: the same types in the same order, the same pixels.
	if err := os.Mkdir(filepath.Join(dir, "apple.iconset"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, kind := range icnsKinds {
		data, err := pngBytes(pictures[kind.pixels])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "apple.iconset", kind.file), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := iconutil("icns", "apple.icns", "apple.iconset"); err != nil {
		t.Skipf("iconutil cannot write an .icns here, as inside a sandbox: %v", err)
	}
	apple, err := os.ReadFile(filepath.Join(dir, "apple.icns"))
	if err != nil {
		t.Fatal(err)
	}
	back, err := readICNS(apple)
	if err != nil {
		t.Fatal(err)
	}
	var theirs, mine []string
	for at := 8; at < len(apple); at += int(binary.BigEndian.Uint32(apple[at+4:])) {
		if code := string(apple[at : at+4]); code != "info" {
			theirs = append(theirs, code)
		}
	}
	for _, kind := range icnsKinds {
		mine = append(mine, kind.code)
		if !alike(back[kind.code], pictures[kind.pixels], false) {
			t.Errorf("Apple's %s does not hold the picture ours does", kind.code)
		}
	}
	if !slices.Equal(theirs, mine) {
		t.Errorf("iconutil writes %v, we write %v", theirs, mine)
	}
}

func TestICO(t *testing.T) {
	var pictures []*image.NRGBA
	for _, size := range windowsSizes {
		pictures = append(pictures, sample(size))
	}
	data, err := writeICO(pictures)
	if err != nil {
		t.Fatal(err)
	}
	back, err := readICO(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != len(windowsSizes) {
		t.Fatalf("%d pictures, want %d", len(back), len(windowsSizes))
	}
	for i, picture := range back {
		want := windowsSizes[len(windowsSizes)-1-i] // largest first
		if picture.Pixels != want || picture.PNG != (want == 256) {
			t.Errorf("entry %d: %d px, PNG %v; want %d px, PNG only for 256", i, picture.Pixels, picture.PNG, want)
		}
		same(t, "ico", picture.Image, sample(want))
	}
	// The mask of the 16 px bitmap: its last row is stored first, and the
	// sample's clear corner is at the top left, so the first row is all
	// zero and the last starts with set bits.
	bitmap := icoBitmap(sample(16))
	mask := bitmap[40+16*16*4:]
	if len(mask) != 16*4 || mask[0] != 0 || mask[15*4] != 0b1111_0000 {
		t.Errorf("mask: %d bytes, first row %08b, last row %08b", len(mask), mask[0], mask[15*4])
	}
	if _, err := writeICO([]*image.NRGBA{sample(512)}); err == nil {
		t.Error("a 512 px picture was put in an icon")
	}
}

func TestSyso(t *testing.T) {
	ico, err := writeICO([]*image.NRGBA{sample(16), sample(256)})
	if err != nil {
		t.Fatal(err)
	}
	for arch, machine := range map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64} {
		object, err := writeSyso(ico, archs[arch])
		if err != nil {
			t.Fatal(err)
		}
		file, err := pe.NewFile(bytes.NewReader(object))
		if err != nil {
			t.Fatalf("%s: not an object file: %v", arch, err)
		}
		if file.Machine != machine || file.Section(".rsrc") == nil {
			t.Errorf("%s: machine %#x, resources %v", arch, file.Machine, file.Section(".rsrc") != nil)
		}
	}
	// The icon is under the id that Wails asks for.
	var resources winres.ResourceSet
	icon, _ := winres.LoadICO(bytes.NewReader(ico))
	must(t, resources.SetIcon(winres.ID(wailsIconID), icon))
	if resources.Get(winres.RT_GROUP_ICON, winres.ID(3), winres.LCIDNeutral) == nil {
		t.Error("no icon group under id 3")
	}
}

// tree is a repository with only what the tool touches, and a stand-in for
// resvg that paints the main artwork blue and the small one red.
func tree(t *testing.T, small bool) string {
	t.Helper()
	root := t.TempDir()
	art, less := []byte("<svg>main</svg>"), []byte("<svg>small</svg>")
	if err := os.MkdirAll(filepath.Join(root, artDir), 0o755); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(root, artDir, "icon.svg"), art, 0o644))
	if small {
		must(t, os.WriteFile(filepath.Join(root, artDir, "icon-small.svg"), less, 0o644))
	}
	before := rasterise
	t.Cleanup(func() { rasterise = before })
	rasterise = func(svg []byte, pixels int) (*image.NRGBA, error) {
		fill := color.NRGBA{0, 0, 255, 255}
		if bytes.Equal(svg, less) || bytes.Equal(svg, forMac(less)) {
			fill = color.NRGBA{255, 0, 0, 255}
		} else if !bytes.Equal(svg, art) && !bytes.Equal(svg, forMac(art)) {
			t.Errorf("asked to draw something that is not the artwork: %.40s", svg)
		}
		img := image.NewNRGBA(image.Rect(0, 0, pixels, pixels))
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:], []byte{fill.R, fill.G, fill.B, fill.A})
		}
		return img, nil
	}
	return root
}

func TestBuild(t *testing.T) {
	for _, small := range []bool{false, true} {
		root := tree(t, small)
		if _, err := build(root); err != nil {
			t.Fatal(err)
		}
		red := func(img image.Image) bool { r, _, _, _ := img.At(0, 0).RGBA(); return r > 0 }
		read := func(path string) []byte {
			data, err := os.ReadFile(filepath.Join(root, path))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}

		icns, err := readICNS(read(outDir + "/macos/AppIcon.icns"))
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range icnsKinds {
			if icns[kind.code] == nil || red(icns[kind.code]) != (small && kind.pixels <= 32) {
				t.Errorf("small art %v: %s (%d px) holds the wrong artwork", small, kind.code, kind.pixels)
			}
		}
		ico, err := readICO(read(outDir + "/windows/app.ico"))
		if err != nil {
			t.Fatal(err)
		}
		var sizes []int
		for _, picture := range ico {
			sizes = append(sizes, picture.Pixels)
			if red(picture.Image) != (small && picture.Pixels <= 32) {
				t.Errorf("small art %v: the %d px picture of the .ico holds the wrong artwork", small, picture.Pixels)
			}
		}
		slices.Sort(sizes)
		if !slices.Equal(sizes, windowsSizes) {
			t.Errorf(".ico sizes %v, want %v", sizes, windowsSizes)
		}
		for _, size := range linuxSizes {
			name := fmt.Sprintf("linux/hicolor/%dx%d/apps/brr.png", size, size)
			img, err := png.Decode(bytes.NewReader(read(outDir + "/" + name)))
			if err != nil || img.Bounds().Dx() != size || red(img) != (small && size <= 32) {
				t.Errorf("small art %v: %s: %v", small, name, err)
			}
		}
		if string(read(outDir+"/linux/hicolor/scalable/apps/brr.svg")) != "<svg>main</svg>" {
			t.Error("the scalable Linux icon is not the artwork")
		}
		if string(read(logoPath)) != "<svg>main</svg>" {
			t.Error("the logo of the pages is not the artwork")
		}
		dock, err := png.Decode(bytes.NewReader(read("cmd/brr-gui/appicon_darwin.png")))
		if err != nil || dock.Bounds().Dx() != 512 {
			t.Errorf("Dock icon: %v", err)
		}
		for _, object := range []string{"cmd/brr-gui/rsrc_windows_amd64.syso", "cmd/brr-gui/rsrc_windows_arm64.syso", "cmd/brr/rsrc_windows_amd64.syso", "cmd/brr/rsrc_windows_arm64.syso"} {
			if _, err := pe.NewFile(bytes.NewReader(read(object))); err != nil {
				t.Errorf("%s: %v", object, err)
			}
		}
		if sheet, err := png.Decode(bytes.NewReader(read(outDir + "/preview.png"))); err != nil || sheet.Bounds().Dy() > 1568 {
			t.Errorf("preview: %v, or too tall to be shown unscaled", err)
		}

		// The check passes now, and fails once the artwork is touched.
		if err := verify(root, nil); err != nil {
			t.Errorf("small art %v: fresh files fail the check: %v", small, err)
		}
		changed := "icon.svg"
		if small {
			changed = "icon-small.svg"
		}
		must(t, os.WriteFile(filepath.Join(root, artDir, changed), []byte("<svg>new</svg>"), 0o644))
		if err := verify(root, nil); err == nil || !strings.Contains(err.Error(), "mise run icons") {
			t.Errorf("small art %v: the check did not notice that %s changed: %v", small, changed, err)
		}
	}
}

// The files in the repository are the ones built from the artwork in it.
func TestRepositoryIconsAreCurrent(t *testing.T) {
	if err := verify("../..", nil); err != nil {
		t.Error(err)
	}
}

// With the real resvg, when mise has put it on the path.
func TestResvg(t *testing.T) {
	if _, err := exec.LookPath("resvg"); err != nil {
		t.Skip("resvg is not on the path: run the tests through mise")
	}
	square := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024"><rect width="1024" height="1024" fill="#f00"/></svg>`)
	edge, err := rasterise(square, 16)
	if err != nil {
		t.Fatal(err)
	}
	if got := edge.NRGBAAt(0, 0); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("edge to edge: the corner is %v, want red", got)
	}
	mac, err := rasterise(forMac(square), 1024)
	if err != nil {
		t.Fatal(err)
	}
	// Apple's grid: clear outside the 824 px body, the artwork inside, a shadow below.
	if got := mac.NRGBAAt(50, 50); got.A != 0 {
		t.Errorf("macOS: the margin is %v, want clear", got)
	}
	if got := mac.NRGBAAt(512, 512); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("macOS: the middle is %v, want red", got)
	}
	if got := mac.NRGBAAt(100, 100); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("macOS: the body does not start sharply at 100: %v", got)
	}
	if got := mac.NRGBAAt(512, 932); got.A == 0 || got.A > 128 || got.R != 0 {
		t.Errorf("macOS: under the body is %v, want a soft black shadow", got)
	}
	if _, err := rasterise([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10"/>`), 16); err == nil {
		t.Error("artwork that is not square was accepted")
	}
}
