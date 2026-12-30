# Action catalogue

One list of rename operations for the core, merged from a [survey of 40 renamers](survey.md): 23 open source, 17 closed source. Everything they offer is covered, except what is [left out](#left-out).

**33 action types in four sets.** Sets A, B and C are built; D is not. A set is a build step, not a priority: see the [plan](../plan.md#action-sets). Each action is one struct plus one registration line.

`brr actions` prints the same list from the code, with every attribute, default and token. The first attribute of each row below is the value that follows `--<type>` on the command line.

## Every action

| Attribute | Meaning |
|---|---|
| `enabled` | `false` keeps the step in the chain but skips it |
| `target` | `name` (default, without the extension), `extension` or `full`. The name is split from its extension once, before the first step; only a `full` step splits it again |
| `only_if` | A regex. Files whose name does not match skip this step |
| `within` | A regex. The step edits only the text it matches |

- **Positions** (`at`) count visible characters; a negative value counts from the end.
- **`occurrence`** is `all` (default), `first`, `last` or a number (negative counts from the end).
- Actions that add a value take `at` (`start`, `end` or a position) and `separator` (default `_`).
- `extension`, `sanitize` and `rename_pairs` always work on the whole name.
- **Accents:** names and the texts of the rules are compared in one Unicode form (NFC), so a typed `é` finds `e` + accent. A changed name is stored in the form it had; only `unicode_normalize` changes the form.
- A step that leaves nothing of a name but its extension (`abc.txt` → `.txt`, a hidden file) is an error for that file.
- Kept as they are: `?` and `.` match one code point, not one visible character; `upper` keeps `ß`; title case turns `4K` into `4k`; `strip` `emoji` also takes `✓` and `☎`.
- A setting that does nothing is a conflict: `insert` `occurrence` without `before` or `after`, `strip` `chars` without `custom`, `extension` `text` without `set` or `append`, `random` `length` with `uuid`, `within` on an action that works on the whole name.

## Set A: required

| Type | Attributes |
|---|---|
| `replace` | `find`, `with`, `wildcards`, `ignore_case`, `occurrence`, `whole_words`, `where: anywhere \| start \| end` |
| `regex` | `pattern`, `with`, `ignore_case`, `occurrence` |
| `add_prefix`, `add_suffix` | `text` |
| `insert` | `text`; `at`, or `before` / `after` a text (with `occurrence`); `overwrite`; `every` (N characters) |
| `remove` | `text`, `wildcards`, `ignore_case`, `occurrence` |
| `remove_prefix`, `remove_suffix` | `text`, `ignore_case` |
| `remove_chars` | `count`, `from: start \| end`, `at` (characters to skip first) |

- Wildcards: `*` is any run of characters, `?` exactly one. They match anywhere in the name; `*` takes as little as possible, except a final `*`, which takes the rest. `with` reuses the matched parts as `$1`, `$2`.
- With wildcards on, `\*`, `\?` and `\\` are the characters themselves.
- In `regex`, `with` reads `$1`, `${name}`, `$&` (the whole match) and `$$`.
- Text fields also read [tokens](#tokens).

## Set B: text only

Pure functions of the name. No file access.

| Type | Does | Attributes |
|---|---|---|
| `case` | Changes case | `to: lower \| upper \| title \| sentence \| invert \| first_letter \| camel \| pascal \| snake \| kebab`, `exceptions` (words kept as written: `CD, iPad`), `small_words`, `delimiters` |
| `strip` | Removes kinds of characters | `class` (a list of `digits`, `letters`, `upper`, `lower`, `symbols`, `brackets`, `spaces`, `emoji`, `custom`), `chars` (the custom set), `where: anywhere \| leading \| trailing`, `keep_only` |
| `clean` | Tidies | `trim`, `collapse_spaces`, `separators_to_spaces`, `split_camel_case`, `remove_bracketed`, `duplicate_words`. With nothing set: trim and collapse spaces |
| `crop` | Removes everything before or after a marker | `before`, `after`, `keep_marker`, `occurrence`, `ignore_case` |
| `move_part` | Moves text | `find`, or `count` and `at`; then `to` (a position), or `before` / `after` a text |
| `swap` | Swaps the two sides of a separator | `separator`, `occurrence` |
| `rearrange` | Splits into fields and rebuilds | `to: "$2 - $1"` (`$-1` is the last field), with `split` (a text) or `pattern` (a regex) |
| `truncate` | Limits length | `max`, `from: end \| start` |
| `pad` | Pads to a width | `width`, `fill`, `side: left \| right` |
| `renumber` | Changes a number already in the name | `occurrence`, `add`, `set`, `width` |
| `replace_list` | Many replacements in one pass | `pairs`, `ignore_case`, `whole_words` |
| `extension` | Changes the extension | `mode: lower \| upper \| set \| append \| remove \| dedupe` (`.jpg.JPG`), `text` |
| `sanitize` | Makes the name legal | `for: windows \| macos \| both`, `with` (replacement character) |
| `transliterate` | Removes accents | `mode: diacritics` |
| `unicode_normalize` | Fixes the Unicode form | `form: nfc \| nfd \| nfkc \| nfkd` |
| `decode` | Undoes URL escapes (`%20`) | — |
| `reformat_date` | Rewrites a date found in the name | `to`, `from` (formats to try, `;` between them), `shift` |

- `pad` `fill`, an `alphabet` and a `separator` cannot hold a character that no name can have, such as `/`.
- `sanitize` with `with: ""` still writes `_` where the name would be empty, hidden or reserved.
- `decode` leaves `%2F`, `%5C`, `%00` and control characters encoded.
- `renumber` writes `set` with its zeros (`set: "007"`), unless `width` is given.
- `replace_list` and `rename_pairs` are the only actions with a list attribute: `--pair FROM TO` on the command line. `replace_list` covers character translations.
- Date formats are built from `YYYY YY MMMM MMM MM M DD D hh mm ss`. A shift looks like `+1d`, `-2h` or `+1y 6mo`.
- Text between `[` and `]` in a date format is kept as it is: `[Date] YYYY`, `[IMG_]YYYYMMDD`.
- A date format cannot hold `/`: no name can.
- A date is not read out of a longer number: `DD.MM.YY` finds none in `15.03.2024`.
- `to` cannot ask for a year, month or day that a `from` format lacks.
- A shift by months or years stops at the last day of the month: 31 Jan `+1mo` is 28 or 29 Feb.
- The GUI's Format fields offer 23 common formats, English-speaking countries first ([`gui/dates.go`](../../gui/dates.go)); any other format can still be typed. A name cannot hold `/` or `:`, so the list uses `-` and `.`.

## Set C: file context

Needs the file's place in the list, its dates, its folder or a lookup file.

| Type | Does | Attributes |
|---|---|---|
| `numbering` | Adds a counter | `start`, `step` (may be negative), `width` (digits, or `auto` to fit the list), `format: decimal \| hex \| octal \| binary \| roman \| letters \| custom`, `alphabet`, `uppercase`, `repeat`, `skip` (`5-7,13`), `reset_per: none \| folder \| extension`, `at`, `separator` |
| `random` | Adds random text | `length`, `chars: alphanumeric \| digits \| letters \| hex \| custom`, `alphabet`, `uuid`, `seed`, `at`, `separator` |
| `add_date` | Adds a date | `format`, `source: modified \| created \| accessed \| now`, `at`, `separator`, `offset`, `timezone: local \| utc` |
| `add_folder_name` | Adds parent folder names | `levels`, `at`, `separator` |
| `template` | Builds the name from tokens | `text: "{date}_{name}_{counter:3}"` |
| `names_from_list` | The nth file takes the nth line | `file` (text, CSV or TSV; the GUI has a Browse… button), `mode: replace \| prefix \| suffix`, `column` |
| `rename_pairs` | Looks up old → new | `pairs` or `file` (CSV, TSV or JSON), `match: whole \| part`, `on_miss: keep \| error`, `ignore_case` |

- `width: auto` fits the largest number given: files that `only_if` skips are not counted, and each `reset_per` group has its own width.
- `start` has 15 digits at most, `step` 9.
- `rename_pairs` with `match: part` makes one pass over the name, as `replace_list` does: `[a, b], [b, a]` swaps.
- **A counter numbers only the files that reach its step**, so `only_if` leaves no gaps.
- **Random text depends on the file and `seed` only**, so a preview shows the same text each time. It never repeats within a run, and letters are lower case because many disks ignore case.
- An empty line in a list keeps that file's name. A list must be UTF-8. It is read when the chain is checked and again when its file changes.
- `names_from_list` drops the spaces around each line. More lines than files is a warning.
- A TSV line is split at its tabs only, with no quoting. CSV reads quoted fields.
- Not built: `numbering` continuing from the highest number already in the folder; `replace_list` from a file.

## Set D: file contents

No new action types: these add tokens and options to the sets above. Each needs a reader for a file format.

| Adds | Used as |
|---|---|
| Hashes: CRC32, MD5, SHA-1, SHA-256 | `{hash:md5}` |
| Photo data: date taken, camera, exposure, place, title, keywords; picture size | `{photo.camera}`, `{image.width}`, `{taken}`; `add_date` with `source: taken`. **Built**: see [tokens](#tokens) |
| Audio tags and sound: artist, album, title, track, year, tempo, length | `{audio.artist}`, `{audio.duration}`. **Built for MP3, M4A, FLAC, Ogg, WAV, AIFF and WMA** |
| Video data: date recorded, length, picture size, frame rate, codec, camera | `{video.duration}`, `{taken}`. **Built for MP4, QuickTime and Matroska** |
| Document data: title, author, date, pages; series and ISBN of a book | `{document.title}`. **Built for PDF, Office, OpenDocument and EPUB** |
| Font names: family, style, version | `{font.family}`. **Built for TrueType, OpenType and WOFF** |
| File type detected from contents | `extension` with `from_content` |
| Other scripts to Latin letters | `transliterate` with `mode: ascii` |
| Repair of wrongly decoded names (`Ã©` → `é`) | `decode` with `charset` |

## Tokens

**Every text field reads tokens** (D29): `--add-prefix "{date}_"`, `with: "{parent} $1"`, or `remove` with `text: "{parent}"`.

- **Exception: regex fields** (`pattern`, `only_if`, `within`), where `{2}` already means "twice".
- Form: `{token}` or `{token:option}`. `{{` and `}}` write literal braces.
- An unknown token is a validation error on that field, never silently kept.
- Tokens: `{name}`, `{ext}` (the original name), `{counter:3}`, `{count}`, `{date:YYYYMMDD}` (modified), `{created}`, `{accessed}`, `{now}`, `{parent:2}`, `{size}`, `{random.string:6}` (letters and digits), `{random.number:4}` (digits), plus set D. No two files of a run get the same random value; too few characters for the files is an error.
- `{column:2}` is a column of the file's line in a list file. It works only after a `names_from_list` step; anywhere else it is an error on the field, and the GUI does not offer it.
- Song tags, from MP3 (ID3 versions 1, 2.2, 2.3 and 2.4; version 1 fills what version 2 left empty), M4A (also `.m4b`, `.m4r`, `.m4p`, `.mp4`), FLAC, Ogg Vorbis and Opus, WAV, AIFF and WMA files: `{audio.title}`, `{audio.artist}`, `{audio.album}`, `{audio.album_artist}`, `{audio.track:2}`, `{audio.disc}`, `{audio.year}`, `{audio.genre}`, `{audio.composer}`, `{audio.bpm}`. A missing tag is empty. In a tag, what a name cannot hold (`/ \ : * ? " < > |`, control characters) becomes `_`, zero-width spaces and direction marks are dropped, and dots and spaces are taken off its ends. Readers: [`core/id3.go`](../../core/id3.go), [`mp4.go`](../../core/mp4.go), [`flac.go`](../../core/flac.go), [`ogg.go`](../../core/ogg.go), [`riff.go`](../../core/riff.go), [`asf.go`](../../core/asf.go).
- The sound of the same files: `{audio.duration}` (`3m25s`; `{audio.duration:s}` gives the seconds) and `{audio.bitrate}` (kilobits a second). Reader: [`sound.go`](../../core/sound.go).
- Photos (JPEG, TIFF, PNG, WebP, HEIC, AVIF, and the raw files DNG, CR2, CR3, NEF, ARW, ORF, RW2, RAF, PEF, SRW): `{photo.camera}`, `{photo.make}`, `{photo.lens}`, `{photo.iso}`, `{photo.aperture}`, `{photo.shutter}` (`1-250` for 1/250 of a second), `{photo.focal}`, `{photo.latitude}`, `{photo.longitude}`, `{photo.title}`, `{photo.author}`, `{photo.keywords}`, `{photo.rating}`. They come from EXIF, XMP and IPTC. `{image.width}` and `{image.height}` are the size of a picture as it is shown, also of a GIF, BMP or PSD file. Readers: [`image.go`](../../core/image.go), [`exif.go`](../../core/exif.go), [`xmp.go`](../../core/xmp.go).
- Videos (MP4, QuickTime, 3GP, Matroska, WebM): `{video.duration}`, `{video.width}`, `{video.height}`, `{video.fps}`, `{video.codec}`, `{video.camera}`. Reader: [`video.go`](../../core/video.go).
- `{taken:YYYYMMDD}` is the date a photo or a video was taken. It has the digits the camera wrote: no time zone moves it. `add_date` with `source: taken` writes the same date.
- Documents (PDF; Word, Excel and PowerPoint; OpenDocument; EPUB): `{document.title}`, `{document.author}`, `{document.created:YYYY}`, `{document.pages}`, and of a book `{document.series}`, `{document.series_number}`, `{document.isbn}`. Readers: [`document.go`](../../core/document.go), [`pdf.go`](../../core/pdf.go).
- Fonts (TrueType, OpenType, their collections, WOFF): `{font.family}`, `{font.style}`, `{font.name}`, `{font.version}`. Reader: [`font.go`](../../core/font.go).
- **A file is opened only when a token of the chain asks for what it holds**, and only the parts that hold it are read, never the whole file. A file of another kind gives an empty value; one that cannot be read is an error on that file.
- Not read: WOFF2 fonts, the older Office files (`.doc`, `.xls`, `.ppt`), AVI videos, the texts of a PDF that is locked with a password, the length of a video that is stored in fragments, the picture size of a RAF file.
- The page number printed on a scanned page, read from its picture (`.jpg`, `.png`, `.tif`, `.heic`, `.bmp`, `.gif`, `.webp`): `{page.number}`, or `{page.number:3}` for `007`; a Roman numeral stays as printed. It is the number in the top or bottom margin, after a word such as "Page" or by itself, and the one that follows the numbers of the pages nearby wins. Nothing is guessed: a page without a number is a problem of that file, or takes the fallback: `{page.number|{name}}`. The window reads pictures on macOS; elsewhere, and in the command-line program, the token is a problem of each file, and the GUI does not offer it. Rules: [`core/page.go`](../../core/page.go).
- Part of a text value (`{name}`, `{ext}`, the texts read from inside a file): `{name:5}` the first 5 characters, `{name:-3}` the last 3, or Python's slice: `{name:2:}` all but the first 2, `{name::-3}` all but the last 3, `{name:2:5}` the 3rd to the 5th. Fallback for an empty value: `{created|unknown}`. It may hold tokens: `{audio.title|{name}}`.
- "Text field" means text that goes into the name or is searched for in it. Settings such as `alphabet`, `skip`, `format` and file paths do not read tokens.
- A token's value is always literal text, even where wildcards are on.
- `numbering`, `add_date`, `add_folder_name` and `random` stay as the route that needs no syntax. They and the tokens read the same value sources, so each is implemented once.
- GUI: typing `{` in such a field lists the tokens at the cursor, with what each gives; `:` then lists the formats of a date or the ways to keep part of a text. Nothing to memorise: [tokens.js](../../gui/frontend/tokens.js).

## Engine options, not actions

| Option | Meaning |
|---|---|
| `select` | Which files the chain applies to (the Filters panel): see the [protocol](../architecture.md#protocol) |
| `order_by` | Order the files are numbered in: `name` (file2 before file10), `modified`, `created`, `size`; `-name` reverses |
| `group_by_stem` | Files sharing a stem (`a.jpg`, `a.xmp`) get the same new name and the same number; each keeps its own extension |
| Conflict policy | Fail (built). Skip or add a suffix: decision D7 |

## Left out

| What | Why |
|---|---|
| Scripting (JavaScript, Pascal, Groovy) | Needs an embedded interpreter and a sandbox, and a script cannot be shown in panels. `regex`, `rearrange` and `template` cover most uses |
| Online lookups (film and TV databases, GPS → address) | Cloud services |
| Email and program metadata (sender and subject, version of an executable) | One parser per format |
| Language-aware title case | Needs a language tagger |
| Copy, move, links, folders made from `/` in the name | Not renames (decision D9) |
| Timestamps, attributes, permissions | Not renames |
| Persistent counters, name encryption, folder watching | State outside the chain |
| Typing a name per file | A GUI feature: edit in the preview, saved as `rename_pairs` |
| Niche options: cycled word lists in counters, 8.3 names, compound extensions (`.tar.gz`), "day ends at", reversing a name, copying a part | Low value; add on request |

## Panel apply order

RegEx → Name → Replace → Case → Remove → Move Parts → Add → Auto Date → Append Folder Name → Numbering → Extension.

Each panel exists once. The panel modes of the GUI write their chain in this order: see [`panels/slots.go`](../../panels/slots.go) for the step each control writes.

## UX improvements worth adopting

| Improvement | Seen in |
|---|---|
| Live preview of every file, with the change highlighted and an "only changed" filter | A Better Finder Rename, Name Mangler, PowerRename |
| Conflict checks before renaming, with optional auto-fix | f2, Name Mangler |
| Reorderable chain, per-step toggle, same action more than once | Name Mangler, Szyszka |
| Result shown after each step | Name Mangler |
| Multi-level undo with a rename history | Name Mangler, f2 |
| Presets that are the YAML/JSON chain | Name Mangler |
| Export old → new as CSV, edit it anywhere, import it back | Double Commander, renameutils, massren |
| Regex groups shown as preview columns | A Better Finder Rename |
| Plain labels and tooltips; tokens listed as they are typed; inactive panels collapsed | — (answers the usual complaints about panel renamers) |

What goes wrong when every panel is on one screen: 100+ controls at once, cryptic short labels, preview only for selected files.

## Sources

- [Survey of 40 renamers](survey.md), with links per tool
