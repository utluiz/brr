Everything the window does, without the window. `brr` is one small program, for a terminal or a script.

To get it on your path: [Install](Install#optional-extras).

## The idea

```sh
brr --replace IMG_ --with Lisbon_ --extension lower -- *.JPG
```

```
IMG_4012.JPG → Lisbon_4012.jpg
IMG_4013.JPG → Lisbon_4013.jpg
IMG_4015.JPG → Lisbon_4015.jpg
3 of 3 items would be renamed. Add --apply to rename them.
```

- **It only shows what would change.** Add `--apply` to rename. Yes, that is on purpose.
- **`--ACTION` starts an action;** the options after it belong to it. Actions run in the order given.
- **`--` ends the options.** The files follow.

Every action and its options: [Actions](Actions), or `brr actions`.

## Rename, and take it back

```sh
brr --replace IMG_ --with Lisbon_ --apply -- *.JPG
```

```
Renamed 3 items. Undo with: brr undo
```

`brr undo` puts back the names of the last run, also one made in the app.

## Say which files

| Option | Does |
|---|---|
| `FILE...` | Renames these items |
| `--in FOLDER` | Renames what is in a folder. Repeatable |
| `--include "*.jpg;*.png"`, `--exclude MASK` | Keeps, or leaves out, the names that match |
| `--kind files\|folders\|both` | What to rename. Default: both |
| `--recursive`, `--hidden` | Also lists subfolders, and hidden items |
| `--files-from FILE` | Reads the names from a file, or `-` for standard input. `-0` for names that end with a NUL byte |
| `--order-by name\|modified\|created\|size` | The order counters follow. `-name` reverses |
| `--group-by-stem` | `a.jpg` and `a.raw` get the same new name |

```sh
brr --numbering --width 3 --in ~/Pictures/Lisbon --include "*.JPG" --order-by modified
find . -name '*.txt' -print0 | brr -0 --files-from - --case lower
```

## Use a config file

```sh
brr -c job.yaml --in ~/Pictures/Lisbon --apply
```

`--print` turns one notation into another and stops:

```sh
brr -c job.yaml --print cli                      # a config file as a command
brr --add-suffix _old --print yaml               # a command as a config file
brr --replace a --with b --print cli --shell powershell
```

The format: [Config files](Config-Files).

## Other commands

| Command | Does |
|---|---|
| `brr undo [JOURNAL]` | Puts back the names of the last run, or of the run whose journal is named |
| `brr gui [FOLDER]` | Opens the app's window on a folder: the current one, if none is named |
| `brr suggest "REQUEST" [FILE...]` | Asks a model on this computer for the rules, and prints them as a config file. `brr suggest --models` lists the models |
| `brr actions` | Lists every action with its options, and every token |
| `brr schema` | Prints the JSON Schema of config files |

## In a script

`--json` prints one JSON object per line instead of text. Its `type` says what the line is:

| `type` | Is | Holds |
|---|---|---|
| `item` | A file | `dir`, `from`, `to`, `changed`, `issues` |
| `problem` | Something wrong with the rules or the list of files | Where it came from, and why |
| `rename` | What `--apply` did | `renamed`, `journal` |
| `undo` | What `brr undo` did | `renamed`, `items`, `started` |

The exit code says how it went:

| Code | Means |
|---|---|
| `0` | Fine |
| `1` | Failed part-way; what was renamed was put back |
| `2` | The command or the config file is wrong |
| `3` | Conflicts, such as two files with the same new name. Nothing was changed |

A mistake in a config file is reported with its line and column:

```
job.yaml:4:5: error: replace has no attribute "fnd"
```
