The usual suspects, and what to do about them.

## The app does not open

| What you see | Do |
|---|---|
| macOS says brr cannot be opened | **System Settings → Privacy & Security → Open Anyway**. The download is not signed with a certificate |
| "Windows protected your PC" | **More info**, then **Run anyway** |
| Linux: nothing happens, with the `.tar.gz` on Ubuntu 23.10 or later | Use the `.deb`, or run `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0` |
| Linux: an error about GTK or WebKitGTK | brr needs GTK 4.8 and WebKitGTK 6.0: Ubuntu 24.04, Debian 12, Fedora 38, or later |

## Rename will not rename

| What you see | Why | Do |
|---|---|---|
| The **Rename** button is dimmed | Nothing is selected, or the rules change no selected name | Select the items: ⌘A (Ctrl+A) |
| Some files keep their names | They are not selected | Only selected items are renamed |
| **Duplicate** in the Status column | Two items would get the same name | Add what tells them apart: a counter, a date |
| A warning about `:` or `?` | Windows does not allow that character | Add a **Clean up → Safe characters** step, or ignore it if the files stay on a Mac |
| "The list changed in the meantime" | Files changed in the folder after the preview | Check the list and rename again |

More on the checks: [Preview and undo](Preview-and-Undo).

## The rules look wrong

| What you see | Why | Do |
|---|---|---|
| Classic shows a plain list instead of its panels | The rules need more than one panel of a kind, or another order | They still work. Edit them in [Recipe mode](Recipe-Mode) |
| A field turns red after `{` | The token is unknown, or the brace is not closed | Pick a token from the list, or write `{{` for a brace |
| A token gives nothing | The file has no such value | Add a fallback: `{audio.title\|{name}}` |
| `{page.number}` is not in the list | Pictures are read on macOS only, in the app | |
| A Tags step says the file cannot be written | Tags are written into MP3 and FLAC files | |

## Create rules with AI

| What you see | Do |
|---|---|
| "The model's answer could not be used" | Say it another way, in shorter steps, or pick another model |
| Apple Intelligence is "not set up" | Choose it: the dialog says what is missing |
| Rules that do something else than you asked | Discard them. The preview is there for exactly this |

## The command line

| What you see | Do |
|---|---|
| `brr: command not found` | Choose **Command Line Tool…** in the app: [Install](Install#optional-extras) |
| Nothing was renamed | Add `--apply`. Without it brr only shows what would change |
| A file is taken for the value of an action | Put `--` before the files: `brr --transliterate -- a.txt` |

## Other things

| What you see | Why |
|---|---|
| A big folder lists 3,000 items | The list stops there; the counts and the rename cover every item |
| **Rename with brr** is missing in Files, on Linux | It shows once Files has started again: log out and in, or run `nautilus -q` |

## Still stuck?

[Report a problem](https://github.com/utluiz/brr/issues), with what you did, what you expected and what happened. The rules as text help a lot: [Share rules](Share-Rules).
