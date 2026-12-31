package core

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// The groups of the tokens that read from inside a file.
const (
	groupPicture  = "Photos and pictures"
	groupVideo    = "Videos"
	groupDocument = "Documents and books"
	groupFont     = "Fonts"
)

// playTime writes how long a song or a video plays: 45s, 3m25s, 1h02m03s.
// With the option "s" it is the number of seconds.
func playTime(d time.Duration, option string) string {
	if d <= 0 {
		return ""
	}
	seconds := int64((d + time.Second/2) / time.Second)
	h, m, s := seconds/3600, seconds/60%60, seconds%60
	switch {
	case option == "s":
		return strconv.FormatInt(seconds, 10)
	case h > 0:
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func checkPlayTime(option string) error {
	if option == "" || option == "s" {
		return nil
	}
	return because(Message{"reason.token.play_time", "the option must be s, for the number of seconds", "Why the option of a token that writes how long a song or a video plays, such as {video.duration:s}, cannot be used; s is written as it is."})
}

var playTimeExamples = []OptionExample{{"s", "In seconds: 205 for 3m25s"}}

// shortNumber writes a number with up to so many digits after its point,
// and none that say nothing: 2.8, 50, 29.97.
func shortNumber(v float64, digits int) string {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	text := strconv.FormatFloat(v, 'f', digits, 64)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

// whole writes a number that counts something, and nothing for none.
func whole(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// shutter writes an exposure time as cameras show it, with a dash for
// the stroke that a name cannot hold: 1-250 for 1/250 of a second. A
// longer time is in seconds: 0.3, 2, 30.
func shutter(top, bottom uint32) string {
	if top == 0 || bottom == 0 {
		return ""
	}
	seconds := float64(top) / float64(bottom)
	// Below a third of a second a camera always shows a fraction; above
	// it only where the time is one, such as 1/2.
	if part := math.Round(1 / seconds); part >= 2 && (seconds < 0.3 || math.Abs(1/seconds-part) < part/100) {
		return "1-" + strconv.FormatFloat(part, 'f', 0, 64)
	}
	return shortNumber(seconds, 1)
}

// registerContentTokens adds the tokens that read from inside a file,
// those of a song's tags apart: see registerAudioTokens.
func registerContentTokens() {
	// text adds a token whose value is a text, of which a part can be kept.
	text := func(name, group, help, kind string, get func(ctx *FileCtx) (string, error)) {
		RegisterToken(TokenInfo{Name: name, Group: group, Help: help, Option: sliceOption, Examples: sliceExamples, reads: []string{kind}},
			checkTextSlice,
			func(ctx *FileCtx, option string) (string, error) {
				value, err := get(ctx)
				if err != nil {
					return "", err
				}
				// The part to keep is counted in what goes into the name,
				// and may itself end in a dot or a space.
				r, _ := parseTextSlice(option)
				if ctx.raw {
					return r.apply(value), nil
				}
				return bareEnds(r.apply(nameSafe(value))), nil
			})
	}
	// plain adds a token whose value is a number, written one way.
	plain := func(name, group, help, kind string, get func(ctx *FileCtx) (string, error)) {
		RegisterToken(TokenInfo{Name: name, Group: group, Help: help, reads: []string{kind}}, nil,
			func(ctx *FileCtx, _ string) (string, error) { return get(ctx) })
	}
	// length adds a token for how long something plays.
	length := func(name, group, help, kind string, get func(ctx *FileCtx) (time.Duration, error)) {
		RegisterToken(TokenInfo{Name: name, Group: group, Help: help, Option: "s for the number of seconds", Examples: playTimeExamples, reads: []string{kind}},
			checkPlayTime,
			func(ctx *FileCtx, option string) (string, error) {
				d, err := get(ctx)
				return playTime(d, option), err
			})
	}
	sound := func(get func(*SoundData) string) func(*FileCtx) (string, error) {
		return func(ctx *FileCtx) (string, error) {
			d, err := ctx.sound()
			if err != nil {
				return "", err
			}
			return get(d), nil
		}
	}
	photo := func(get func(*ImageData) string) func(*FileCtx) (string, error) {
		return func(ctx *FileCtx) (string, error) {
			d, err := ctx.image()
			if err != nil {
				return "", err
			}
			return get(d), nil
		}
	}
	video := func(get func(*VideoData) string) func(*FileCtx) (string, error) {
		return func(ctx *FileCtx) (string, error) {
			d, err := ctx.video()
			if err != nil {
				return "", err
			}
			return get(d), nil
		}
	}
	document := func(get func(*DocumentData) string) func(*FileCtx) (string, error) {
		return func(ctx *FileCtx) (string, error) {
			d, err := ctx.document()
			if err != nil {
				return "", err
			}
			return get(d), nil
		}
	}
	font := func(get func(*FontData) string) func(*FileCtx) (string, error) {
		return func(ctx *FileCtx) (string, error) {
			d, err := ctx.font()
			if err != nil {
				return "", err
			}
			return get(d), nil
		}
	}

	RegisterToken(TokenInfo{Name: "audio.bpm", Group: groupSong, Help: "The beats a minute of a song, from its tags", Option: "number of digits, such as 3", reads: []string{"audio"}},
		checkDigits,
		func(ctx *FileCtx, option string) (string, error) {
			tags, err := ctx.audio()
			if err != nil || tags.BPM == 0 {
				return "", err
			}
			width, _ := strconv.Atoi(option)
			return fmt.Sprintf("%0*d", width, tags.BPM), nil
		})
	length("audio.duration", groupSong, "How long a song plays, such as 3m25s", "sound", func(ctx *FileCtx) (time.Duration, error) {
		d, err := ctx.sound()
		if err != nil {
			return 0, err
		}
		return d.Duration, nil
	})
	plain("audio.bitrate", groupSong, "The kilobits a second of a song's sound, such as 320", "sound", sound(func(d *SoundData) string { return whole(d.Bitrate) }))

	text("photo.camera", groupPicture, "The camera a photo was taken with, such as iPhone 15 Pro", "image", photo(func(d *ImageData) string { return d.Model }))
	text("photo.make", groupPicture, "The maker of the camera a photo was taken with, such as Canon", "image", photo(func(d *ImageData) string { return d.Make }))
	text("photo.lens", groupPicture, "The lens a photo was taken with", "image", photo(func(d *ImageData) string { return d.Lens }))
	plain("photo.iso", groupPicture, "The ISO speed a photo was taken at, such as 400", "image", photo(func(d *ImageData) string { return whole(d.ISO) }))
	plain("photo.aperture", groupPicture, "The aperture a photo was taken at, such as 2.8", "image", photo(func(d *ImageData) string { return shortNumber(d.Aperture, 1) }))
	plain("photo.shutter", groupPicture, "The exposure time of a photo: 1-250 for 1/250 of a second", "image", photo(func(d *ImageData) string { return shutter(d.ExposureTop, d.ExposureBottom) }))
	plain("photo.focal", groupPicture, "The focal length a photo was taken at, in millimetres, such as 50", "image", photo(func(d *ImageData) string { return shortNumber(d.FocalLength, 1) }))
	place := func(get func(*ImageData) float64) func(*FileCtx) (string, error) {
		return photo(func(d *ImageData) string {
			if !d.Placed {
				return ""
			}
			return strconv.FormatFloat(get(d), 'f', 5, 64)
		})
	}
	plain("photo.latitude", groupPicture, "The latitude of the place a photo was taken at, in degrees, such as -23.55052", "image", place(func(d *ImageData) float64 { return d.Latitude }))
	plain("photo.longitude", groupPicture, "The longitude of the place a photo was taken at, in degrees, such as -46.63331", "image", place(func(d *ImageData) float64 { return d.Longitude }))
	text("photo.title", groupPicture, "The title given to a photo in a photo program", "image", photo(func(d *ImageData) string { return d.Title }))
	text("photo.author", groupPicture, "The photographer, as the camera or a photo program wrote the name in a photo", "image", photo(func(d *ImageData) string { return d.Author }))
	text("photo.keywords", groupPicture, "The keywords given to a photo, with commas between them", "image", photo(func(d *ImageData) string { return d.Keywords }))
	plain("photo.rating", groupPicture, "The stars given to a photo, from 1 to 5", "image", photo(func(d *ImageData) string { return whole(d.Rating) }))
	plain("image.width", groupPicture, "The width of a picture, in pixels", "image", photo(func(d *ImageData) string { return whole(d.Width) }))
	plain("image.height", groupPicture, "The height of a picture, in pixels", "image", photo(func(d *ImageData) string { return whole(d.Height) }))

	length("video.duration", groupVideo, "How long a video plays, such as 3m25s", "video", func(ctx *FileCtx) (time.Duration, error) {
		d, err := ctx.video()
		if err != nil {
			return 0, err
		}
		return d.Duration, nil
	})
	plain("video.width", groupVideo, "The width of a video's picture, in pixels", "video", video(func(d *VideoData) string { return whole(d.Width) }))
	plain("video.height", groupVideo, "The height of a video's picture, in pixels, such as 1080", "video", video(func(d *VideoData) string { return whole(d.Height) }))
	plain("video.fps", groupVideo, "The pictures a second a video shows, such as 29.97", "video", video(func(d *VideoData) string { return shortNumber(d.FPS, 3) }))
	text("video.codec", groupVideo, "The way a video's picture is compressed, such as h264", "video", video(func(d *VideoData) string { return d.Codec }))
	text("video.camera", groupVideo, "The camera or the phone a video was recorded with", "video", video(func(d *VideoData) string {
		if d.Model != "" {
			return d.Model
		}
		return d.Make
	}))

	text("document.title", groupDocument, "The title of a document or a book, from inside a PDF, Word, Excel, PowerPoint, OpenDocument or EPUB file", "document", document(func(d *DocumentData) string { return d.Title }))
	text("document.author", groupDocument, "The author of a document or a book, from inside the file", "document", document(func(d *DocumentData) string { return d.Author }))
	RegisterToken(TokenInfo{Name: "document.created", Group: groupDocument, Help: "The date a document says it was written, or a book published", Option: "date format, such as YYYYMMDD", OptionKind: OptionDate, reads: []string{"document"}},
		checkDateFormat,
		func(ctx *FileCtx, option string) (string, error) {
			d, err := ctx.document()
			if err != nil || d.Created.IsZero() {
				return "", err
			}
			if option == "" {
				option = "YYYY-MM-DD"
			}
			layout, err := ParseDateLayout(option)
			if err != nil {
				return "", err
			}
			return layout.Format(d.Created), nil
		})
	plain("document.pages", groupDocument, "The number of pages of a document, or of slides of a presentation", "document", document(func(d *DocumentData) string { return whole(d.Pages) }))
	text("document.series", groupDocument, "The series a book belongs to", "document", document(func(d *DocumentData) string { return d.Series }))
	text("document.series_number", groupDocument, "The place of a book in its series, such as 3", "document", document(func(d *DocumentData) string { return d.SeriesNumber }))
	text("document.isbn", groupDocument, "The ISBN of a book", "document", document(func(d *DocumentData) string { return d.ISBN }))

	text("font.family", groupFont, "The family of a font, such as Fira Sans", "font", font(func(d *FontData) string { return d.Family }))
	text("font.style", groupFont, "The style of a font, such as Bold Italic", "font", font(func(d *FontData) string { return d.Style }))
	text("font.name", groupFont, "The full name of a font, such as Fira Sans Bold Italic", "font", font(func(d *FontData) string { return d.Name }))
	text("font.version", groupFont, "The version of a font, such as 1.002", "font", font(func(d *FontData) string { return d.Version }))
}
