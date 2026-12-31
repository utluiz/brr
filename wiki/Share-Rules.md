Rules are text. Copy them out to keep, to send to a colleague or to run in a script; paste them in to use them again.

## Export and import

Open **Import / Export…**, or **File → Import / Export Rules…** (⌘E, or Ctrl+E on Windows and Linux).

![The rules of the window as a config file, with Copy and Import](images/import-export.png)

| Show as | Use it for |
|---|---|
| **Command (macOS, Linux)** | A line to paste into a terminal: [Command line](Command-Line) |
| **Command (PowerShell)** | The same, quoted for Windows |
| **Config file (YAML)** or **(JSON)** | A file to keep, or to run with `brr -c`: [Config files](Config-Files) |

- **Copy** takes the text as shown.
- **To import**, paste a command or a config file into the box and press **Import**. brr works out which of the three it is. The rules in the window are replaced.

Whatever goes out comes back in unchanged, so the window, the terminal and a config file are three ways to write the same rules.

## Saved recipes

In [Recipe mode](Recipe-Mode), **Save these steps…** keeps the rules under a name, ready for one click in any folder.

A saved recipe is a YAML config file in the `recipes` folder of brr's [settings folder](Files-and-Settings):

- Copy the file to share the recipe, or to move it to another computer.
- Drop a config file there and it shows up as a recipe.
- Run one from a terminal with `brr -c`.

## What is not in the rules

The rules say how to rename, never what. No folder and no list of files is in an export, so the same rules work anywhere.
