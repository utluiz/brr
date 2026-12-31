Every token, by what it reads. How to use them: [Tokens](Tokens). `brr actions` prints the same list from the program.

After a colon comes an option: a **date format** (`{date:YYYY-MM-DD}`), a **number of digits** (`{counter:3}`) or a **part to keep** (`{name:5}`, `{name:-3}`, `{name:2:5}`). After a bar comes a fallback for an empty value: `{audio.title|{name}}`.

## File

| Token | Gives | Option |
|---|---|---|
| `{name}` | The original name, without its extension | Part to keep |
| `{ext}` | The original extension, without the dot | Part to keep |
| `{parent}` | The name of the folder the file is in | Folders up: `{parent:2}` |
| `{size}` | The size of the file, in bytes | |

## Counting

| Token | Gives | Option |
|---|---|---|
| `{counter}` | A number that goes up by one for each file, from 1 | Digits: `{counter:3}` |
| `{count}` | How many files are in the list | |
| `{random.string}` | Random letters and digits, different for every file | Characters: `{random.string:6}` |
| `{random.number}` | A random number of 6 digits, different for every file | Digits: `{random.number:4}` |
| `{column}` | A column of the file's line in a list file, after a [`names_from_list`](Actions#names_from_list) action | Column: `{column:2}` |

## Dates

| Token | Gives |
|---|---|
| `{date}` | The date the file was last modified |
| `{created}` | The date the file was created |
| `{accessed}` | The date the file was last opened |
| `{now}` | The current date |
| `{taken}` | The date a photo or a video was taken, from inside the file |

All take a date format: `{taken:YYYYMMDD}`.

| Letters | Give | Letters | Give |
|---|---|---|---|
| `YYYY`, `YY` | `2026`, `26` | `DD`, `D` | `04`, `4` |
| `MMMM`, `MMM` | `June`, `Jun` | `hh`, `mm`, `ss` | Hours, minutes, seconds |
| `MM`, `M` | `06`, `6` | `[text]` | The text as it is: `[IMG_]YYYYMMDD` |

## Songs

From MP3, M4A, FLAC, Ogg, Opus, WAV, AIFF and WMA files.

| Token | Gives |
|---|---|
| `{audio.title}`, `{audio.artist}`, `{audio.album}` | Title, artist, album |
| `{audio.album_artist}`, `{audio.composer}`, `{audio.genre}`, `{audio.year}` | Artist of the whole album, composer, genre, year |
| `{audio.track}`, `{audio.disc}`, `{audio.bpm}` | Track, disc, beats a minute. Digits: `{audio.track:2}` |
| `{audio.duration}` | How long it plays: `3m25s`; `{audio.duration:s}` gives the seconds |
| `{audio.bitrate}` | Kilobits a second: `320` |

## Photos and pictures

From JPEG, TIFF, PNG, WebP, HEIC, AVIF and raw files (DNG, CR2, CR3, NEF, ARW, ORF, RW2, RAF, PEF, SRW).

| Token | Gives |
|---|---|
| `{photo.camera}`, `{photo.make}`, `{photo.lens}` | `iPhone 15 Pro`, `Canon`, the lens |
| `{photo.iso}`, `{photo.aperture}`, `{photo.shutter}`, `{photo.focal}` | `400`, `2.8`, `1-250` (for 1/250 of a second), `50` |
| `{photo.latitude}`, `{photo.longitude}` | Where it was taken, in degrees |
| `{photo.title}`, `{photo.author}`, `{photo.keywords}`, `{photo.rating}` | What a photo program wrote; the rating is 1 to 5 |
| `{image.width}`, `{image.height}` | The size in pixels, also of GIF, BMP and PSD files |

## Videos

From MP4, QuickTime, 3GP, Matroska and WebM files.

| Token | Gives |
|---|---|
| `{video.duration}` | How long it plays: `3m25s`; `{video.duration:s}` gives the seconds |
| `{video.width}`, `{video.height}`, `{video.fps}` | `1920`, `1080`, `29.97` |
| `{video.codec}`, `{video.camera}` | `h264`, the camera or phone |

## Documents

From PDF, Word, Excel, PowerPoint, OpenDocument and EPUB files.

| Token | Gives |
|---|---|
| `{document.title}`, `{document.author}` | Title, author |
| `{document.created}` | The date it says it was written. Date format: `{document.created:YYYY}` |
| `{document.pages}` | Pages, or slides |
| `{document.series}`, `{document.series_number}`, `{document.isbn}` | Of a book |

## Fonts

From TrueType, OpenType and WOFF files.

| Token | Gives |
|---|---|
| `{font.family}`, `{font.style}` | `Fira Sans`, `Bold Italic` |
| `{font.name}`, `{font.version}` | `Fira Sans Bold Italic`, `1.002` |

## Scanned pages

| Token | Gives |
|---|---|
| `{page.number}` | The page number printed on a scanned page, read from its picture. Digits: `{page.number:3}` |

Only in the app on macOS. A page without a readable number is flagged rather than guessed: give it a fallback, `{page.number|{name}}`.

## Not read

WOFF2 fonts, the older Office files (`.doc`, `.xls`, `.ppt`), AVI videos, and PDFs locked with a password.
