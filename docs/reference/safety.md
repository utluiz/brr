# Rename safety

macOS behaviour is tested on an APFS volume. **Windows behaviour is from documentation only** until the tests run on Windows ([how](tooling.md#local-first)).

## Hazards

| Hazard | Handling | Default |
|---|---|---|
| Two files get the same new name | Detect; never pick a winner | error |
| New name already taken by an untouched file | Check against the folder snapshot; rename with a no-replace system call | error |
| Swaps and chains (a→b, b→a; a→b, b→c) | Reorder; one temporary name per cycle | automatic |
| Case-insensitive volumes (default on APFS and NTFS) | Compare names case-folded; probe per volume | — |
| Case-only rename (`a.txt` → `A.txt`) | Recognise as the same file; rename directly | automatic |
| Unicode forms (é as one or two code points) | APFS treats both as equal, so normalise when comparing. Never change the output form | — |
| Windows reserved names (`CON`, `NUL`, `COM1`…), characters `<>:"/\|?*`, trailing dot or space | Validate every new name | error on Windows, warning on macOS |
| Empty name, `.`, `..`, path separator in name | Validate | error |
| Name longer than 255 units | Validate | error |
| Name longer than 255 bytes: too long for Linux servers, and for Mac OS Extended and FAT disks when it has accents | Validate | warning; error on Linux |
| FAT disk on macOS: a name with accents is listed in a different spelling from the one that renames it | Try the other spellings when the file is there and the rename says it is not | automatic |
| Path longer than 260 on Windows | Use long-path form; other apps may still fail | warning |
| Folder renamed together with its contents | Deepest items first | automatic |
| Symlinks | Rename the link, never follow: what a link leads to is neither read for a token nor written into | error on a rule that writes a tag |
| Two renames at once, or Undo during a rename | The second is refused: a lock file in the state folder | error |
| A file replaced or edited after the preview | Before the run starts, compare each item with what the preview saw: its type, on macOS and Linux the number the disk knows it by, and for a file its size and date. Nothing is renamed | error |
| A file replaced during the run | Look at each item again right before its step; stop, roll back, report | error |
| A file gone at the start, with another under its name by its step | Hold what has the name to what the preview saw; stop, roll back, report | error |
| A renamed file replaced before a rollback, or gone or swapped right after its step | Put back only what the run can tell it renamed; leave the rest, report, offer Undo | error |
| A subfolder that cannot be read | List the rest and say what is missing. The app asks before it renames; the CLI stops | question in the app, error in the CLI |
| Failure mid-batch (permissions, locked files) | Stop, roll back from the journal, report | error |
| Crash mid-batch | The journal notes each step before it runs and confirms it after, and reaches the disk about once a second. Undo puts back the confirmed steps and looks in the folder for the one that was under way. After a power cut, steps of the last second can stay renamed | — |

## Network folders

Required: the app works in mounted network folders (SMB and NFS shares, mapped drives, UNC paths). **Not tested**: it needs a real share on both OSes.

| Difference from a local disk | Handling |
|---|---|
| The no-replace rename may be unsupported | Fall back to check, then rename. A short race remains |
| Case rules and legal names are the server's | Probe each folder; names illegal on the other OS are warnings everywhere |
| Listing and reading file details are slow | One directory read per folder; dates and sizes only when used; a run asks about each item before it starts, before its step and after it; scan and apply report progress and can be cancelled |
| Other people change the folder | The snapshot can be stale, so every rename still refuses to replace, and a run stops before it starts at a file that changed since |
| The connection drops mid-batch | Stop and roll back what can be reached. The journal is on the local disk, so undo works once the share is back |
| Files locked or in use | Reported per file; the batch is rolled back |

## Ordering

With unique targets, the renames inside one folder form only chains and simple cycles.

1. Drop unchanged items.
2. Chain: rename from the free end backwards.
3. Cycle: move one member to a temporary name, rename the rest as a chain, then move the temporary to its target.
4. Every step refuses to replace an existing file.

## Patterns

| Engine | Lookaround and backreferences | Notes |
|---|---|---|
| Go `regexp` | no | Built in; linear time |
| Go [`regexp2`](https://github.com/dlclark/regexp2) (used, D3) | yes | Pure Go port of the .NET engine; `$1` and `${name}` in replacements; backtracking cap and timeout |
| Rust `regex` / `fancy-regex` | no / yes | Only relevant if the core were Rust |

Users of renamers expect Perl-style features such as lookaround. A match is substituted in place: text that does not match is kept.

Wildcard semantics: see the [action catalogue](actions.md#set-a-required).

## Prior art

| Tool | Worth copying | Avoid |
|---|---|---|
| [f2](https://github.com/ayoisaiah/f2) | Dry-run default, chained find/replace pairs, opt-in auto-fix, JSON output, undo | Modifiers that apply to the whole command rather than one step |
| [rnr](https://github.com/ismaelgv/rnr) | Dry-run default, same-file check for case-only renames, deepest-first order | Treats cycles as errors |
| [brename](https://github.com/shenwei356/brename) | Pre-flight checks; undo that refuses to overwrite | Applies by default |
| [mmv](https://manpages.debian.org/bookworm/mmv/mmv.1.en.html) | Temporary name to break cycles | |
| [Advanced Renamer](https://www.advancedrenamer.com/user_guide/complete_guide) | Ordered method list, collision rules, undo history | CLI can only run a saved file |
| [ffmpeg filters](https://ffmpeg.org/ffmpeg-filters.html) | | Nested mini-language with several escaping levels |

CLI parsing: Go's `pflag` can read repeated flags in order (`ParseAll`), but a hand-written parser over the action registry is simpler for this grammar. `kong` and `urfave/cli` have no documented way (unverified).

## Go for the core

Go and Rust are roughly tied on filesystem work: in both, the standard rename replaces an existing file, so the no-replace system calls are called directly.

| Need | Go choice | Note |
|---|---|---|
| Regex with lookaround | [`regexp2`](https://github.com/dlclark/regexp2) | Actively maintained |
| YAML | The YAML organisation's `yaml` v4 (used); [`goccy/go-yaml`](https://github.com/goccy/go-yaml) was the alternative | The old `gopkg.in/yaml.v3` is archived; [comparison](https://recursiveai.org/oneyaml/articles/golang-yaml/) |
| JSON Schema | Written from the action registry (`core/schema.go`); no library | [`invopop/jsonschema`](https://github.com/invopop/jsonschema) would still need the `type`-tagged union assembled by hand |
| Action list decoding | Registry: `type` name → constructor | The one thing Rust would derive for free |
| Unicode forms, case folding | `golang.org/x/text` | |
| Visible characters | `rivo/uniseg` | |
| No-replace rename | `golang.org/x/sys` (macOS `renamex_np`, Windows `MoveFileEx`) | `unix.RenamexNp` with `RENAME_EXCL`; `windows.MoveFileEx` without the replace flag. The Windows side compiles but has not run |

What Go buys: fast builds, one language for core, CLI and GUI shell, and Windows binaries built from the Mac. What it costs: no sum types, so an unknown or half-filled action is caught by tests and validation rather than by the compiler.

## Sources

- Windows: [naming files](https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file), [path length](https://learn.microsoft.com/en-us/windows/win32/fileio/maximum-file-path-limitation), [MoveFileExW](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-movefileexw)
- macOS: [APFS FAQ](https://developer.apple.com/library/archive/documentation/FileManagement/Conceptual/APFS_Guide/FAQ/FAQ.html), [rename(2)](https://keith.github.io/xcode-man-pages/rename.2.html)
- Conflict handling: [f2](https://f2.freshman.tech/guide/conflict-detection), [rnr solver](https://github.com/ismaelgv/rnr/blob/master/src/solver.rs)
- Regex: [regexp2](https://github.com/dlclark/regexp2), [fancy-regex](https://docs.rs/fancy-regex/latest/fancy_regex/)
- Go libraries: [choosing a YAML library](https://recursiveai.org/oneyaml/articles/golang-yaml/), [yaml.v3 archived](https://recursiveai.org/oneyaml/articles/yaml-v3-alternative/), [invopop/jsonschema](https://pkg.go.dev/github.com/invopop/jsonschema), [Go rename behaviour on Windows](https://github.com/golang/go/commit/92c57363e0b4d193c4324e2af6902fe56b7524a0)
