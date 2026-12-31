brr keeps a small folder of its own, and touches nothing else unless you ask.

## The settings folder

| System | Folder |
|---|---|
| macOS | `~/Library/Application Support/brr` |
| Windows | `%AppData%\brr` |
| Linux | `~/.config/brr` |

| Inside | Holds |
|---|---|
| `settings.json` | The mode, theme, language, zoom, last folder, window size and columns |
| `rules.json` | The rules as you left them: a [config file](Config-Files) |
| `recipes/` | Your [saved recipes](Share-Rules), one YAML file each |
| `history/` | What each rename did, so that it can be undone |
| `ai/` | Models you downloaded for [Create rules with AI](Create-Rules-with-AI) |

Delete the folder to start again from nothing. Keys for AI services are not in it: they are in the system's password store.

## Move things elsewhere

| Variable | Does |
|---|---|
| `BRR_STATE_DIR` | Uses this folder as the settings folder: for a second set of settings, or a test |
| `BRR_AI_DIR` | Keeps downloaded models in this folder, for instance on a bigger disk |

```sh
BRR_STATE_DIR=~/brr-test brr -c job.yaml --in ~/Pictures/Lisbon --apply
```

## What brr changes outside it

Only what you choose from a menu, and each can be taken back the same way:

- **Command Line Tool…** adds `brr` to the path.
- **Show in Explorer's Right-Click Menu** (Windows) adds **Rename with brr** to Explorer.

## What goes over the network

Nothing, unless you ask:

- **Check for Updates…** asks GitHub for the latest version.
- **Create rules with AI** downloads a model when you choose one, or sends your request to the service you gave a key for.
- The **Online** tab of the [pattern editor](Pattern-Editor) opens a site in your browser.
