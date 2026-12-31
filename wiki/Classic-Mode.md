Every rule on one screen. It looks like a cockpit, but you only touch the switches you need.

![The rule panels of Classic mode, with Name, Auto Date, Numbering and Extension in use](images/classic-panels.png)

## How it works

- **Fill in a panel and it is on.** A panel in use gets a dark outline and a small ↺ that clears it.
- **The tick beside a panel's title** switches it off without losing what you typed.
- **The number beside the title is the order.** Panels always run from 1 to 11, whatever order you fill them in.
- **The line at the bottom** lists the rules in use, in order.
- **Reset All** clears every panel.

## The panels

| # | Panel | Does | Good to know |
|---|---|---|---|
| 1 | **RegEx** | Replaces what a regular expression matches | **Simple** takes the wildcards `*` and `?` instead. **…** opens the [pattern editor](Pattern-Editor) |
| 2 | **Name** | Keeps, removes or replaces the whole name | *Fixed* reads [tokens](Tokens): `{date}_{counter:3}` |
| 3 | **Replace** | Replaces one text with another | **Match case**, **First only** |
| 4 | **Case** | lower, UPPER, Title, Sentence, camelCase, snake_case and more | **Except** keeps words as typed: `CD, iPad` |
| 5 | **Remove** | Removes characters by position, by text or by kind | First n, Last n, From…to, Characters, Words, Crop, Digits, Letters, Symbols, Accents, Trim, Double spaces, Leading dots |
| 6 | **Move Parts** | Moves the first or last characters elsewhere | To start, to end or to a position |
| 7 | **Add** | Adds a prefix, a suffix, or a text at a position | **Word space** turns `MyFile` into `My File` |
| 8 | **Auto Date** | Adds a date of the file | Modified, Created, Opened, Today, or Taken (from inside a photo or a video). **Offset** moves it: `+1d` |
| 9 | **Append Folder Name** | Adds the name of the folder | **Levels** adds the folders above it too |
| 10 | **Numbering** | Adds a counter | Start, Step, Pad, Roman numerals or letters, **Per folder** |
| 11 | **Extension** | Changes the extension | lower, UPPER, Fixed, Extra, Remove |
| 12 | **Filters** | Chooses what the list shows | Mask `*.jpg;*.png`, Except, files or folders, Hidden, Subfolders, **Keep pairs together** (`photo.jpg` and `photo.raw` get the same name) |

Point at any field for a sentence about what it does.

## When Classic is not enough

Classic has one panel of each kind. Two replacements in a row, or a rule that runs out of the usual order, need [Recipe mode](Recipe-Mode). Rules that Classic cannot show in its panels open here as a read-only list: they still preview and rename.

Every panel maps to an [action](Actions), which is what the [command line](Command-Line) and [config files](Config-Files) speak.
