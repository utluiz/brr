// Command pack turns the programs that `mise run build` leaves in dist/
// into the files a user downloads. Everything happens on this machine.
//
//	go run ./tools/pack -version 0.1.0 -id br.com.didache.brr
//
// The version is a number such as 1.2.3, or 1.2.3-rc.1 for a release
// candidate. The app's icon comes from assets/icon/generated/, which `mise run icons`
// builds. The Windows programs already carry theirs.
//
// It writes:
//
//	dist/macos-universal/brr.app            the app, for Intel and Apple Silicon, with the CLI in it
//	dist/macos-universal/brr                the CLI, likewise
//	dist/release/brr-<v>-macos.dmg          the app, to drag into Applications
//	dist/release/brr-cli-<v>-macos.zip
//	dist/release/brr-<v>-windows-<arch>.zip the app, with the CLI in bin\
//	dist/release/brr-cli-<v>-windows-<arch>.zip
//	dist/release/brr_<v>_<arch>.deb         the app and the CLI, for Ubuntu and Debian
//	dist/release/brr-<v>-linux-<arch>.tar.gz
//	dist/release/brr-cli-<v>-linux-<arch>.tar.gz
//	dist/release/SHA256SUMS
//
// With -local it packs for this machine alone, which is quick, and leaves
// the downloads as they are:
//
//	dist/local/brr.app                      on a Mac: the app, for its processor
//	dist/local/brr                          the CLI, likewise
//	dist/local/brr_<v>_<arch>.deb           on Linux: the downloads of its processor
//	dist/local/brr-<v>-linux-<arch>.tar.gz
//
// The downloads of every system are made on a Mac: the macOS app is signed
// and its disk image built with macOS tools. See linux.go for Linux.
//
// The app brings the CLI with it, so that its menu can have a terminal find
// it: Command Line Tool… (platform/clitool). The two have one name on a Mac
// and on Windows, so the CLI lies in a folder of its own there.
//
// The app is signed ad hoc, which needs no certificate. That makes it a
// valid bundle, not a trusted one: macOS still asks the user to approve a
// downloaded copy. See docs/reference/tooling.md#signing.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"brr/gui"
	"brr/platform/clitool"
	"brr/platform/launch"
	versions "brr/tools/version"
)

const (
	appName = "brr"
	cliName = "brr"
	notices = "THIRD-PARTY-NOTICES.txt"
	// iconName is the app's icon in the bundle: Contents/Resources/AppIcon.icns.
	iconName = "AppIcon"
	// toolInApp is where the CLI lies in the bundle, the place of macOS for
	// the programs an app brings, and toolInZip where it lies in the
	// Windows download. clitool.Beside looks for it there.
	toolInApp = "Contents/" + clitool.InBundle
	toolInZip = clitool.InFolder
)

// windows maps the build folders to the names users know the processors by.
var windows = []struct{ dir, label string }{
	{"windows-amd64", "x64"},
	{"windows-arm64", "arm64"},
}

func main() {
	version := flag.String("version", "", "version of the release, such as 0.1.0, or 0.2.0-rc.1 for a release candidate (required)")
	id := flag.String("id", "", "identifier of the app, such as com.yourname.brr: the macOS bundle and the Linux desktop entry (required)")
	dist := flag.String("dist", "dist", "folder that holds the build")
	icon := flag.String("icon", "assets/icon/generated/macos/AppIcon.icns", "icon of the macOS app")
	icons := flag.String("icons", "assets/icon/generated/linux/hicolor", "icons of the Linux app, as an icon theme files them")
	local := flag.Bool("local", false, "pack for this machine alone, in dist/local/, and leave the downloads alone")
	flag.Parse()
	if err := pack(*dist, *version, *id, *icon, *icons, *local); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func pack(dist, version, id, icon, icons string, local bool) error {
	if _, err := versions.Parse(version); err != nil {
		return fmt.Errorf("-version: %w", err)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`).MatchString(id) {
		return fmt.Errorf("-id must look like com.yourname.brr, not %q", id)
	}
	noticesPath := filepath.Join(dist, notices)
	if local && runtime.GOOS == "linux" {
		return packLocalLinux(dist, version, id, icons, noticesPath)
	}
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("the downloads are made on macOS: the app is signed and its disk image built with macOS tools. On Linux, -local packs for this machine")
	}
	if local {
		return packLocal(dist, version, id, icon, noticesPath)
	}
	if strings.HasPrefix(id, "com.example.") {
		fmt.Fprintf(os.Stderr, "pack: %s is a placeholder; set your own bundle_id in mise.toml before a public release\n", id)
	}
	release := filepath.Join(dist, "release")
	universalDir := filepath.Join(dist, "macos-universal")
	for _, dir := range []string{release, universalDir} {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	// macOS: one program for both processors, so there is one download.
	clis := []string{filepath.Join(dist, "macos-arm64", "brr"), filepath.Join(dist, "macos-amd64", "brr")}
	apps := []string{filepath.Join(dist, "macos-arm64", "brr-gui"), filepath.Join(dist, "macos-amd64", "brr-gui")}
	// The CLI is linked by Go alone, so it carries the oldest macOS that Go
	// itself runs on. Asking all four keeps the app from claiming less.
	macOS, err := minMacOS(append(clis, apps...)...)
	if err != nil {
		return err
	}
	cli := filepath.Join(universalDir, cliName)
	if err := universal(cli, clis...); err != nil {
		return err
	}
	app := filepath.Join(universalDir, appName+".app")
	if err := bundle(app, version, id, macOS, noticesPath, icon, apps, clis); err != nil {
		return err
	}
	// The CLI in the app before the app: a signature covers what is inside.
	for _, made := range []string{cli, filepath.Join(app, toolInApp, cliName), app} {
		if err := sign(made); err != nil {
			return err
		}
	}
	if err := diskImage(filepath.Join(release, fmt.Sprintf("%s-%s-macos.dmg", appName, version)), app, icon); err != nil {
		return err
	}
	if err := zipFiles(filepath.Join(release, fmt.Sprintf("%s-cli-%s-macos.zip", cliName, version)),
		entry{cliName, cli, 0o755}, entry{notices, noticesPath, 0o644}); err != nil {
		return err
	}

	if err := packWindows(release, dist, version, noticesPath); err != nil {
		return err
	}

	if err := packLinux(release, dist, version, id, icons, noticesPath); err != nil {
		return err
	}

	names, err := checksums(release)
	if err != nil {
		return err
	}
	for _, name := range names {
		fmt.Println(filepath.Join(release, name))
	}
	return nil
}

// packWindows makes the downloads for Windows: no installer yet, so a zip
// of each program. The app's holds the CLI too, in a folder of its own:
// both programs are named brr.exe, and Command Line Tool… of the app's
// menu looks for the CLI there (platform/clitool).
func packWindows(release, dist, version, noticesPath string) error {
	for _, w := range windows {
		if err := zipFiles(filepath.Join(release, fmt.Sprintf("%s-%s-windows-%s.zip", appName, version, w.label)),
			entry{appName + ".exe", filepath.Join(dist, w.dir, "brr-gui.exe"), 0o755},
			entry{toolInZip + "/" + cliName + ".exe", filepath.Join(dist, w.dir, "brr.exe"), 0o755},
			entry{notices, noticesPath, 0o644}); err != nil {
			return err
		}
		if err := zipFiles(filepath.Join(release, fmt.Sprintf("%s-cli-%s-windows-%s.zip", cliName, version, w.label)),
			entry{cliName + ".exe", filepath.Join(dist, w.dir, "brr.exe"), 0o755}, entry{notices, noticesPath, 0o644}); err != nil {
			return err
		}
	}
	return nil
}

// packLocal makes the app and the CLI for this Mac's processor alone, in
// dist/local/: the app as a user gets it, without the minutes that the
// other systems and the disk image take. The downloads are left alone.
func packLocal(dist, version, id, icon, noticesPath string) error {
	built := filepath.Join(dist, "macos-"+runtime.GOARCH)
	builtCLI, builtApp := filepath.Join(built, "brr"), filepath.Join(built, "brr-gui")
	macOS, err := minMacOS(builtCLI, builtApp)
	if err != nil {
		return fmt.Errorf("%w (run `mise run package:local`, which builds them first)", err)
	}
	dir := filepath.Join(dist, "local")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cli, app := filepath.Join(dir, cliName), filepath.Join(dir, appName+".app")
	if err := copyFile(cli, builtCLI, 0o755); err != nil {
		return err
	}
	if err := bundle(app, version, id, macOS, noticesPath, icon, []string{builtApp}, []string{builtCLI}); err != nil {
		return err
	}
	for _, made := range []string{cli, filepath.Join(app, toolInApp, cliName), app} {
		if err := sign(made); err != nil {
			return err
		}
	}
	fmt.Println(cli)
	fmt.Println(app)
	return nil
}

// sign signs a program or an app ad hoc, which needs no certificate. It is
// a variable so that a test can pack programs that are not real ones.
var sign = func(path string) error {
	return run("codesign", "--force", "--sign", "-", path)
}

// universal joins programs built for different processors into one file
// that runs on each of them. It does the job of Apple's lipo, so packaging
// does not depend on Xcode being set up.
func universal(out string, thin ...string) error {
	type part struct {
		cpu, sub uint32
		data     []byte
	}
	var parts []part
	for _, path := range thin {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%w (run `mise run build` first)", err)
		}
		f, err := macho.NewFile(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		// The top byte of the subtype holds flags that do not belong in the index.
		parts = append(parts, part{uint32(f.Cpu), f.SubCpu & 0x00ffffff, data})
	}

	// The index is big-endian whatever the processors: a count, then for
	// each program its processor, offset, size and alignment. Each program
	// starts on a 16 KB boundary, the page size of Apple Silicon.
	const alignBits = 14
	var index bytes.Buffer
	put := func(values ...uint32) {
		for _, v := range values {
			binary.Write(&index, binary.BigEndian, v)
		}
	}
	put(macho.MagicFat, uint32(len(parts)))
	offset := int64(8 + 20*len(parts))
	offsets := make([]int64, len(parts))
	for i, p := range parts {
		offset = (offset + 1<<alignBits - 1) &^ (1<<alignBits - 1)
		if offset+int64(len(p.data)) > 1<<32-1 {
			return fmt.Errorf("%s would be larger than 4 GB", out)
		}
		offsets[i] = offset
		put(p.cpu, p.sub, uint32(offset), uint32(len(p.data)), alignBits)
		offset += int64(len(p.data))
	}

	file, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(index.Bytes()); err != nil {
		return err
	}
	for i, p := range parts {
		if _, err := file.WriteAt(p.data, offsets[i]); err != nil {
			return err
		}
	}
	return file.Close()
}

// minMacOS returns the newest "oldest macOS this runs on" among programs,
// such as "13.0", for the app's Info.plist. A wrong value there lets the
// app start on a system it then fails on.
func minMacOS(paths ...string) (string, error) {
	const (
		versionMinMacOS = 0x24 // LC_VERSION_MIN_MACOSX: version in the third word
		buildVersion    = 0x32 // LC_BUILD_VERSION: version in the fourth word
	)
	var newest uint32
	for _, path := range paths {
		f, err := macho.Open(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
		for _, load := range f.Loads {
			raw := load.Raw()
			if len(raw) < 16 {
				continue
			}
			var v uint32
			switch f.ByteOrder.Uint32(raw) {
			case versionMinMacOS:
				v = f.ByteOrder.Uint32(raw[8:])
			case buildVersion:
				v = f.ByteOrder.Uint32(raw[12:])
			}
			newest = max(newest, v)
		}
		f.Close()
	}
	if newest == 0 {
		return "", fmt.Errorf("%s: no minimum macOS version recorded", strings.Join(paths, ", "))
	}
	return fmt.Sprintf("%d.%d", newest>>16, newest>>8&0xff), nil
}

// bundle builds the macOS app: a folder that Finder shows as one item. It
// holds the app's program, built from programs, and the CLI, built from tools.
func bundle(app, version, id, macOS, noticesPath, icon string, programs, tools []string) error {
	for _, dir := range []string{"Contents/MacOS", "Contents/Resources", toolInApp} {
		if err := os.MkdirAll(filepath.Join(app, dir), 0o755); err != nil {
			return err
		}
	}
	if err := universal(filepath.Join(app, "Contents/MacOS", appName), programs...); err != nil {
		return err
	}
	if err := universal(filepath.Join(app, toolInApp, cliName), tools...); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(app, "Contents/Info.plist"), infoPlist(version, id, macOS), 0o644); err != nil {
		return err
	}
	// What Finder calls the app's service, in each language of the app but
	// English: Info.plist has the English words.
	for _, language := range gui.Languages[2:] {
		dir := filepath.Join(app, "Contents/Resources", language.ID+".lproj")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, servicesTable), serviceNames(language.ID), 0o644); err != nil {
			return err
		}
	}
	if err := copyFile(filepath.Join(app, "Contents/Resources", notices), noticesPath, 0o644); err != nil {
		return err
	}
	art, err := os.ReadFile(icon)
	if err != nil {
		return fmt.Errorf("%w (run `mise run icons` first)", err)
	}
	return os.WriteFile(filepath.Join(app, "Contents/Resources", iconName+".icns"), art, 0o644)
}

// released is the version without what marks a release candidate: 1.2.3
// for 1.2.3-rc.1.
func released(version string) string {
	if number, err := versions.Parse(version); err == nil {
		return number.Release()
	}
	return version
}

// plistStart is how a property list of macOS begins.
const plistStart = xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
	`<plist version="1.0">` + "\n<dict>\n"

// servicesTable is where macOS looks up what to call a bundle's services
// in a language: Contents/Resources/<language>.lproj/ServicesMenu.strings.
const servicesTable = "ServicesMenu.strings"

// serviceNames is that table for a language of the app: what Finder calls
// the app's entry on a system in that language. macOS finds the words by
// the ones Info.plist has, which are the English ones. A system in a
// language the app does not have shows those.
func serviceNames(lang string) []byte {
	var b bytes.Buffer
	b.WriteString(plistStart + "\t<key>")
	xml.EscapeText(&b, []byte(gui.Entry(gui.English)))
	b.WriteString("</key>\n\t<string>")
	xml.EscapeText(&b, []byte(gui.Entry(lang)))
	b.WriteString("</string>\n</dict>\n</plist>\n")
	return b.Bytes()
}

// infoPlist describes the app to macOS.
func infoPlist(version, id, macOS string) []byte {
	// macOS asks before an app reads these places and shows this reason.
	const why = "brr lists and renames the files in the folder you choose."
	var b bytes.Buffer
	b.WriteString(plistStart)
	text := func(key, value string) {
		b.WriteString("\t<key>" + key + "</key>\n\t<string>")
		xml.EscapeText(&b, []byte(value))
		b.WriteString("</string>\n")
	}
	text("CFBundleDevelopmentRegion", "en")
	text("CFBundleDisplayName", appName)
	text("CFBundleExecutable", appName)
	text("CFBundleIconFile", iconName)
	text("CFBundleIdentifier", id)
	text("CFBundleInfoDictionaryVersion", "6.0")
	// The languages the app speaks. For a system in one of them, macOS
	// writes its own part of the window in it too: the file dialogs, and
	// the entries it adds to the menus.
	b.WriteString("\t<key>CFBundleLocalizations</key>\n\t<array>\n")
	for _, language := range gui.Languages[1:] {
		b.WriteString("\t\t<string>" + language.ID + "</string>\n")
	}
	b.WriteString("\t</array>\n")
	text("CFBundleName", appName)
	text("CFBundlePackageType", "APPL")
	// People read the first. macOS compares the second, which holds numbers
	// alone: a release candidate carries the number of its release there.
	text("CFBundleShortVersionString", version)
	text("CFBundleVersion", released(version))
	text("LSApplicationCategoryType", "public.app-category.utilities")
	text("LSMinimumSystemVersion", macOS)
	b.WriteString("\t<key>NSHighResolutionCapable</key>\n\t<true/>\n")
	for _, place := range []string{"Desktop", "Documents", "Downloads", "NetworkVolumes", "RemovableVolumes"} {
		key := "NS" + place + "UsageDescription"
		if !strings.HasSuffix(place, "Volumes") {
			key = "NS" + place + "FolderUsageDescription"
		}
		text(key, why)
	}
	// Get Info asks Finder by script when Finder's own service is switched off.
	text("NSAppleEventsUsageDescription", "brr asks Finder to show Get Info for the items you choose.")
	// The app's service: an entry for files and folders in Finder's
	// right-click menu and in Finder → Services. Choosing it sends the app
	// the message with the items: see cmd/brr-gui/service_darwin.go. The
	// port is the app's name. A service that sets no condition at all is
	// listed switched off, for the user to switch on in System Settings: the
	// empty condition switches it on. The entry's words are English here:
	// serviceNames has them in the app's other languages.
	b.WriteString("\t<key>NSServices</key>\n\t<array>\n\t\t<dict>\n")
	b.WriteString("\t\t\t<key>NSMenuItem</key>\n\t\t\t<dict>\n\t\t\t\t<key>default</key>\n\t\t\t\t<string>")
	xml.EscapeText(&b, []byte(gui.Entry(gui.English)))
	b.WriteString("</string>\n\t\t\t</dict>\n")
	b.WriteString("\t\t\t<key>NSMessage</key>\n\t\t\t<string>" + launch.FinderMessage + "</string>\n")
	b.WriteString("\t\t\t<key>NSPortName</key>\n\t\t\t<string>" + appName + "</string>\n")
	b.WriteString("\t\t\t<key>NSRequiredContext</key>\n\t\t\t<dict/>\n")
	b.WriteString("\t\t\t<key>NSSendFileTypes</key>\n\t\t\t<array>\n\t\t\t\t<string>public.item</string>\n\t\t\t</array>\n")
	b.WriteString("\t\t</dict>\n\t</array>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

// diskImage builds the download for macOS: a read-only image that shows
// the app beside a shortcut to the Applications folder. The mounted volume
// wears the app's icon.
func diskImage(out, app, icon string) error {
	work, err := os.MkdirTemp(filepath.Dir(out), ".dmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	stage, draft, volume := filepath.Join(work, "stage"), filepath.Join(work, "draft.dmg"), filepath.Join(work, "volume")
	if err := os.Mkdir(stage, 0o755); err != nil {
		return err
	}
	// ditto keeps the signature's extended attributes; a plain copy may not.
	if err := run("ditto", app, filepath.Join(stage, filepath.Base(app))); err != nil {
		return err
	}
	if err := os.Symlink("/Applications", filepath.Join(stage, "Applications")); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(stage, ".VolumeIcon.icns"), icon, 0o644); err != nil {
		return err
	}
	// Finder shows .VolumeIcon.icns only on a volume flagged as having an
	// icon of its own. The flag lives on the volume, and building an image
	// from a folder does not carry it over, so it is set on a writable draft.
	if err := run("hdiutil", "create", "-quiet", "-volname", appName, "-srcfolder", stage, "-fs", "HFS+", "-format", "UDRW", "-ov", draft); err != nil {
		return err
	}
	if err := run("hdiutil", "attach", "-quiet", "-nobrowse", "-noautoopen", "-mountpoint", volume, draft); err != nil {
		return err
	}
	flagged := run("xattr", "-wx", "com.apple.FinderInfo", customIcon, volume)
	if err := run("hdiutil", "detach", "-quiet", volume); err != nil {
		return err
	}
	if flagged != nil {
		return flagged
	}
	return run("hdiutil", "convert", "-quiet", draft, "-format", "UDZO", "-ov", "-o", out)
}

// customIcon is a folder's Finder information with one flag set: the folder
// has an icon of its own (kHasCustomIcon, 0x0400, in the ninth byte).
const customIcon = "0000000000000000040000000000000000000000000000000000000000000000"

type entry struct {
	name string // inside the archive
	path string // on disk
	mode os.FileMode
}

func zipFiles(out string, entries ...entry) error {
	file, err := os.Create(out)
	if err != nil {
		return err
	}
	defer file.Close()
	w := zip.NewWriter(file)
	for _, e := range entries {
		info, err := os.Stat(e.path)
		if err != nil {
			return fmt.Errorf("%w (run `mise run build` first)", err)
		}
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: info.ModTime()}
		header.SetMode(e.mode)
		dst, err := w.CreateHeader(header)
		if err != nil {
			return err
		}
		src, err := os.Open(e.path)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return file.Close()
}

// checksums writes SHA256SUMS for the files in dir, in the format that
// `shasum -a 256 -c` and `sha256sum -c` read, and returns the file names.
func checksums(dir string) ([]string, error) {
	const list = "SHA256SUMS"
	found, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range found {
		if f.Type().IsRegular() && f.Name() != list && !strings.HasPrefix(f.Name(), ".") {
			names = append(names, f.Name())
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		sum := sha256.New()
		_, err = io.Copy(sum, file)
		file.Close()
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "%x  %s\n", sum.Sum(nil), name)
	}
	return append(names, list), os.WriteFile(filepath.Join(dir, list), []byte(b.String()), 0o644)
}

func copyFile(to, from string, mode os.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return fmt.Errorf("%w (run `mise run build` first)", err)
	}
	return os.WriteFile(to, data, mode)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return nil
}
