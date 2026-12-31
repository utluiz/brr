Every rule brr knows: 34 actions, each with a config example and what it does to a name.

## How to read this page

- **Each example is one entry of `actions:`** in a [config file](Config-Files).
- **On the [command line](Command-Line)** the same action is a flag with dashes: `add_prefix` is `--add-prefix`. The first option listed is the value that follows the flag: `--add-prefix 2026_`.
- **In the app**, the heading of each group is a button of [Recipe mode](Recipe-Mode)'s palette.
- **Every action also takes** `enabled`, `target`, `only_if` and `within`: [Config files](Config-Files#options-every-action-takes).
- **Text options read [tokens](Tokens)**, such as `{date}` and `{counter:3}`.
- An action edits the name without its extension, unless it says otherwise.

`brr actions` prints this list from the program itself, so it is never out of date.

| Group | Actions |
|---|---|
| [Replacing](#replacing) | [`replace`](#replace), [`regex`](#regex), [`replace_list`](#replace_list), [`rename_pairs`](#rename_pairs) |
| [Adding](#adding) | [`add_prefix`](#add_prefix), [`add_suffix`](#add_suffix), [`insert`](#insert), [`add_folder_name`](#add_folder_name), [`random`](#random) |
| [Removing](#removing) | [`remove`](#remove), [`remove_prefix`](#remove_prefix), [`remove_suffix`](#remove_suffix), [`remove_chars`](#remove_chars), [`strip`](#strip), [`crop`](#crop), [`truncate`](#truncate) |
| [Changing case](#changing-case) | [`case`](#case) |
| [Numbers](#numbers) | [`numbering`](#numbering), [`renumber`](#renumber), [`pad`](#pad) |
| [Moving](#moving) | [`move_part`](#move_part), [`swap`](#swap), [`rearrange`](#rearrange) |
| [Cleaning up](#cleaning-up) | [`clean`](#clean), [`sanitize`](#sanitize), [`transliterate`](#transliterate), [`decode`](#decode), [`unicode_normalize`](#unicode_normalize) |
| [Dates](#dates) | [`add_date`](#add_date), [`reformat_date`](#reformat_date) |
| [The extension](#the-extension) | [`extension`](#extension) |
| [New names](#new-names) | [`template`](#template), [`names_from_list`](#names_from_list) |
| [Tags](#tags) | [`set_tag`](#set_tag) |

## Replacing

### `replace`

Replaces a text.

```yaml
- type: replace
  find: IMG_
  with: Lisbon_
```

`IMG_4012.jpg` → `Lisbon_4012.jpg`

| Option | Does |
|---|---|
| `find` | The text to find |
| `with` | The text to put in its place. Empty removes the text |
| `wildcards` | `*` matches any run of characters and `?` exactly one; `with` reads what they matched as `$1`, `$2` |
| `ignore_case` | Matches upper and lower case alike |
| `occurrence` | Which matches to replace: `all` (default), `first`, `last` or a number |
| `whole_words` | Matches only whole words |
| `where` | Where the text must be: `anywhere` (default), `start` or `end` |

With wildcards:

```yaml
- type: replace
  find: "IMG_*"
  with: "Photo $1"
  wildcards: true
```

`IMG_4012.jpg` → `Photo 4012.jpg`

### `regex`

Replaces what a regular expression matches. The [pattern editor](Pattern-Editor) helps to write one.

```yaml
- type: regex
  pattern: '(\d{2})-(\d{2})-(\d{4})'
  with: '$3-$2-$1'
```

`invoice 14-01-2026.pdf` → `invoice 2026-01-14.pdf`

| Option | Does |
|---|---|
| `pattern` | The regular expression to find |
| `with` | The replacement: `$1` or `${name}` is a group, `$&` the whole match, `$$` a dollar sign |
| `ignore_case` | Matches upper and lower case alike |
| `occurrence` | `all` (default), `first`, `last` or a number |

### `replace_list`

Replaces several texts in one go. Where two could match, the one listed first wins.

```yaml
- type: replace_list
  pairs:
    - [ä, ae]
    - [ö, oe]
    - [ß, ss]
```

`Größe und Maße.txt` → `Groesse und Masse.txt`

Also: `ignore_case`, `whole_words`. On the command line: `--replace-list --pair ä ae --pair ö oe`.

### `rename_pairs`

Looks up each whole name, extension included, in a list of old and new names.

```yaml
- type: rename_pairs
  pairs:
    - [IMG_4012.jpg, cathedral.jpg]
    - [IMG_4013.jpg, tram 28.jpg]
```

`IMG_4012.jpg` → `cathedral.jpg`, `IMG_4013.jpg` → `tram 28.jpg`; other files keep their names.

| Option | Does |
|---|---|
| `pairs` | The old and new names |
| `file` | A CSV, TSV or JSON file of old and new names, instead of `pairs` |
| `match` | `whole` (default) matches the whole name; `part` replaces the old text wherever it is |
| `on_miss` | For a name that is not in the list: `keep` it (default), or `error` |
| `ignore_case` | Matches upper and lower case alike |

## Adding

### `add_prefix`

Adds a text at the start.

```yaml
- type: add_prefix
  text: "2026_"
```

`report.pdf` → `2026_report.pdf`

### `add_suffix`

Adds a text at the end, before the extension.

```yaml
- type: add_suffix
  text: _final
```

`report.pdf` → `report_final.pdf`

### `insert`

Inserts a text at a position, or beside another text.

```yaml
- type: insert
  text: "-"
  at: 4
```

`20260614 notes.txt` → `2026-0614 notes.txt`

| Option | Does |
|---|---|
| `text` | The text to insert |
| `at` | Where: `start`, `end`, or a number of characters in; negative counts from the end |
| `before`, `after` | Inserts beside this text instead of at a position, with `occurrence` to say which match |
| `overwrite` | Writes over the characters at the position instead of moving them |
| `every` | Inserts after every N characters: `every: 4` turns `202606141005` into `2026-0614-1005` |

```yaml
- type: insert
  text: " (draft)"
  after: report
```

`report 2026.pdf` → `report (draft) 2026.pdf`

### `add_folder_name`

Adds the name of the folder the file is in.

```yaml
- type: add_folder_name
  at: start
  separator: " - "
```

`IMG_4012.jpg` in `Lisbon` → `Lisbon - IMG_4012.jpg`

Also: `levels`, how many folders up to include (default 1).

### `random`

Adds random characters. No two files of a run get the same ones.

```yaml
- type: random
  length: 6
  chars: hex
```

`photo.jpg` → `photo_079fe2.jpg`

| Option | Does |
|---|---|
| `length` | The number of characters (default 8) |
| `chars` | `alphanumeric` (default), `digits`, `letters`, `hex`, or `custom` with `alphabet` |
| `uuid` | Adds a UUID instead |
| `seed` | Change it to get other values; the same seed gives the same text again |
| `at`, `separator` | Where (default `end`), and the text between (default `_`) |

## Removing

### `remove`

Removes a text.

```yaml
- type: remove
  text: " (copy)"
```

`notes (copy).txt` → `notes.txt`

Also: `wildcards`, `ignore_case`, `occurrence`.

### `remove_prefix`

Removes a text from the start, where the name starts with it.

```yaml
- type: remove_prefix
  text: IMG_
```

`IMG_4012.jpg` → `4012.jpg`

Also: `ignore_case`.

### `remove_suffix`

Removes a text from the end, where the name ends with it.

```yaml
- type: remove_suffix
  text: _final
```

`report_final.pdf` → `report.pdf`

Also: `ignore_case`.

### `remove_chars`

Removes a number of characters.

```yaml
- type: remove_chars
  count: 3
  from: end
```

`report_v2.pdf` → `report.pdf`

| Option | Does |
|---|---|
| `count` | How many characters to remove |
| `from` | Which end to count from: `start` (default) or `end` |
| `at` | Characters to skip first: `count: 2`, `at: 4` turns `IMG_4012` into `IMG_12` |

### `strip`

Removes a kind of character.

```yaml
- type: strip
  class: digits,symbols
```

`mix_tape#12 (live).mp3` → `mixtape (live).mp3`

| Option | Does |
|---|---|
| `class` | One or more of `digits`, `letters`, `upper`, `lower`, `symbols`, `brackets`, `spaces`, `emoji`, `custom` |
| `chars` | The characters that `custom` stands for |
| `where` | `anywhere` (default), `leading` or `trailing` |
| `keep_only` | Keeps these characters and removes all the others: `class: digits`, `keep_only: true` turns `IMG_4012 (edited)` into `4012` |

### `crop`

Removes everything before, or after, a text.

```yaml
- type: crop
  before: " - "
```

`The Quiet Hours - Last Platform.mp3` → `Last Platform.mp3`

| Option | Does |
|---|---|
| `before`, `after` | Removes everything before, or after, this text |
| `keep_marker` | Keeps the text itself; without it the text goes too |
| `occurrence` | Which match to cut at: `first` (default), `last` or a number |
| `ignore_case` | Matches upper and lower case alike |

### `truncate`

Shortens to a number of characters.

```yaml
- type: truncate
  max: 11
```

`a very long name for a short file.txt` → `a very long.txt`

Also: `from`, which end to cut off: `end` (default) or `start`.

## Changing case

### `case`

Changes upper and lower case.

```yaml
- type: case
  to: title
  exceptions: "CD, iPad"
```

`my ipad and a cd.txt` → `My iPad And A CD.txt`

| `to` | Gives |
|---|---|
| `lower`, `upper` | `like this`, `LIKE THIS` |
| `title`, `sentence` | `Like This`, `Like this` |
| `first_letter` | Raises the first letter of each word and leaves the rest |
| `invert` | Swaps upper and lower case |
| `camel`, `pascal` | `likeThis`, `LikeThis` |
| `snake`, `kebab` | `like_this`, `like-this` |

Also: `exceptions` (words always written as given), `small_words` (words that title case keeps in lower case, such as `a, of, the`), `delimiters` (the characters that separate words).

## Numbers

### `numbering`

Adds a number that counts up.

```yaml
- type: numbering
  width: 3
```

`beach.jpg`, `castle.jpg`, `tram.jpg` → `beach_001.jpg`, `castle_002.jpg`, `tram_003.jpg`

| Option | Does |
|---|---|
| `start`, `step` | The first number, and how much to add each time (default 1 and 1; a negative step counts down) |
| `width` | The number of digits, or `auto` (default) to fit the list |
| `format` | `decimal` (default), `hex`, `octal`, `binary`, `roman`, `letters`, or `custom` with `alphabet` |
| `uppercase` | Writes hex, Roman numerals and letters in capitals |
| `repeat` | Gives each number to this many files |
| `skip` | Numbers never to use, such as `5-7,13` |
| `reset_per` | Starts again for each `folder` or `extension` |
| `at`, `separator` | Where (default `end`), and the text between (default `_`) |

```yaml
- type: numbering
  format: roman
  uppercase: true
  at: start
  separator: ". "
```

`intro.md`, `method.md`, `results.md` → `I. intro.md`, `II. method.md`, `III. results.md`

### `renumber`

Changes a number that is already in the name.

```yaml
- type: renumber
  width: 3
```

`track 7.mp3` → `track 007.mp3`

| Option | Does |
|---|---|
| `occurrence` | Which number of the name: `first` (default), `last`, a number, or `all` |
| `add` | Adds this to the number; negative takes away: `add: 100` turns `page 7` into `page 107` |
| `set` | Replaces the number with this one |
| `width` | At least this many digits, with zeros in front |

### `pad`

Fills the name up to a number of characters.

```yaml
- type: pad
  width: 4
```

`7.png` → `0007.png`

Also: `fill`, the character to fill with (default `0`); `side`, `left` (default) or `right`.

## Moving

### `move_part`

Moves a part of the name to another place.

```yaml
- type: move_part
  find: " draft"
  to: end
```

`report draft 2026.pdf` → `report 2026 draft.pdf`

| Option | Does |
|---|---|
| `find` | The text to move |
| `count`, `at` | Moves this many characters instead, from this position |
| `to` | Where the part goes: `start`, `end`, or a number of characters in |
| `before`, `after` | Puts the part beside this text instead |

### `swap`

Swaps the parts on either side of a separator.

```yaml
- type: swap
  separator: " - "
```

`Last Platform - The Quiet Hours.mp3` → `The Quiet Hours - Last Platform.mp3`

Also: `occurrence`, which separator to swap around: `first` (default), `last`, a number, or `all` to reverse every part (`2026.06.14` → `14.06.2026`).

### `rearrange`

Splits the name into parts and puts them in a new order.

```yaml
- type: rearrange
  split: "_"
  to: "$2 $1 ($3)"
```

`Doe_Jane_2026.pdf` → `Jane Doe (2026).pdf`

| Option | Does |
|---|---|
| `to` | The new text: `$1` is the first part, `$-1` the last, `$0` the whole name |
| `split` | The text that separates the parts |
| `pattern` | A regular expression that separates them, instead of a text |

## Cleaning up

### `clean`

Tidies spaces, separators and brackets. With nothing set, it trims the ends and turns several spaces into one.

```yaml
- type: clean
  separators_to_spaces: true
  collapse_spaces: true
  trim: true
```

`meeting_notes.v2   final.txt` → `meeting notes v2 final.txt`

| Option | Does |
|---|---|
| `trim` | Removes the spaces at the start and at the end |
| `collapse_spaces` | Turns several spaces in a row into one |
| `separators_to_spaces` | Turns `_` and `.` into spaces; a dot between two digits stays |
| `split_camel_case` | `MyHolidayPhotos` → `My Holiday Photos` |
| `remove_bracketed` | Removes text in `( )`, `[ ]` and `{ }`, with the brackets |
| `duplicate_words` | `the the final final report` → `the final report` |

### `sanitize`

Replaces characters that a file name cannot have.

```yaml
- type: sanitize
```

`what? when: now.txt` → `what_ when_ now.txt`

Also: `for`, the system whose rules to follow: `windows`, `macos` or `both` (default); `with`, what to put in place of the character (default `_`; empty removes it).

### `transliterate`

Removes accents from letters.

```yaml
- type: transliterate
```

`Résumé Zoë.docx` → `Resume Zoe.docx`

### `decode`

Turns web codes such as `%20` back into characters.

```yaml
- type: decode
```

`Annual%20Report%20(final).pdf` → `Annual Report (final).pdf`

### `unicode_normalize`

Stores accented letters in one standard way. The name looks the same; programs that compare names byte by byte stop disagreeing about it.

```yaml
- type: unicode_normalize
  form: nfc
```

`form`: `nfc` (default) stores a letter and its accent as one character, `nfd` as two; `nfkc` and `nfkd` also turn look-alike characters, such as full-width letters, into the plain ones.

## Dates

### `add_date`

Adds a date of the file.

```yaml
- type: add_date
  format: YYYY-MM-DD
  at: start
```

`beach.jpg` → `2026-06-14_beach.jpg`

| Option | Does |
|---|---|
| `format` | How to write the date, from `YYYY YY MMMM MMM MM M DD D hh mm ss`. Other letters go between `[` and `]` |
| `source` | `modified` (default), `created`, `accessed`, `now`, or `taken`: the date a photo or a video was taken, read from inside the file |
| `offset` | Moves the date first: `+1d` a day later, `-2h` two hours earlier, `+1y 6mo` |
| `timezone` | `local` (default) or `utc` |
| `at`, `separator` | Where, and the text between (default `_`) |

A name cannot hold `/` or `:`, so dates use `-` and `.`.

### `reformat_date`

Rewrites a date that is already in the name.

```yaml
- type: reformat_date
  to: YYYY-MM-DD
  from: DD-MM-YYYY
```

`invoice 14-01-2026.pdf` → `invoice 2026-01-14.pdf`

| Option | Does |
|---|---|
| `to` | How to write the date |
| `from` | How it is written now. Several formats, with `;` between them, are tried in order. Default: `YYYY-MM-DD;YYYY.MM.DD;YYYY_MM_DD;YYYYMMDD;DD-MM-YYYY;DD.MM.YYYY` |
| `shift` | Moves the date first: `shift: +1d` with `to: "D MMM YYYY"` turns `notes 2026-01-31` into `notes 1 Feb 2026` |

## The extension

### `extension`

Changes the extension.

```yaml
- type: extension
  mode: lower
```

`IMG_4012.JPG` → `IMG_4012.jpg`

| `mode` | Does | Example |
|---|---|---|
| `lower`, `upper` | Changes its case | `.JPG` → `.jpg` |
| `set` | Replaces it, or adds one, with `text` | `text: jpeg`: `.JPG` → `.jpeg` |
| `append` | Adds another after it, with `text` | `text: bak`: `notes.txt` → `notes.txt.bak` |
| `remove` | Takes it off | `README.txt` → `README` |
| `dedupe` | Removes a repeated one | `holiday.jpg.JPG` → `holiday.jpg` |

## New names

### `template`

Builds the whole name from [tokens](Tokens).

```yaml
- type: template
  text: "{date:YYYY-MM-DD}_{parent}_{counter:3}"
```

`IMG_4012.jpg`, `IMG_4013.jpg` in `Lisbon` → `2026-06-14_Lisbon_001.jpg`, `2026-06-14_Lisbon_002.jpg`

### `names_from_list`

Takes the names from a list file: the first file gets the first line, and so on.

```yaml
- type: names_from_list
  file: names.txt
```

With `cathedral` and `tram 28` in `names.txt`: `IMG_4012.jpg`, `IMG_4013.jpg` → `cathedral.jpg`, `tram 28.jpg`

| Option | Does |
|---|---|
| `file` | A text file with one name per line, or a CSV or TSV file, in UTF-8 |
| `mode` | `replace` the name (default), or add the line as a `prefix` or a `suffix` |
| `column` | The column of a CSV or TSV file that holds the name (default 1) |

An empty line keeps that file's name. After this action, `{column:2}` reads another column of the file's line.

## Tags

### `set_tag`

Writes a text into a tag of an MP3 or FLAC file. It leaves the name alone: [File tags](File-Tags).

```yaml
- type: set_tag
  field: audio.title
  match: '^(\d+) (.+)$'
  text: '$2'
```

`01 Last Platform.mp3` gets the title `Last Platform`.

| Option | Does |
|---|---|
| `field` | The tag: `audio.title`, `audio.artist`, `audio.album`, `audio.album_artist`, `audio.composer`, `audio.genre`, `audio.year`, `audio.track`, `audio.disc` or `audio.bpm` |
| `text` | What to write. Empty takes the tag away |
| `match` | A regular expression on the name; `text` then reads its groups as `$1`, `$2` |
