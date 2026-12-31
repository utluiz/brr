# Plan

**brr** (Bulk Rename Repeat) is a bulk file renamer: a core that applies a **chain of actions** to file names, driven by a CLI, a config file, or a GUI that only builds the chain. Based on the [requirements](requirements.md).

**Stack: Go for everything, with a Wails v3 GUI** (decisions D1 and D13). **Phases 0–4 and the actions of phase 5 are built; on Windows only GitHub's machines have run them, in the tests and the window check:** see [Status](#status).

| # | Phase | Delivers | Done when | Needs |
|---|---|---|---|---|
| 0 | Setup | Go module; local tasks for dev, test, check and build; licence check | One command each; tests also pass on Windows; no GPL dependency | D1, D14, D26, D27 |
| 1 | Protocol | Action set A, token syntax, YAML/JSON, JSON Schema, pure preview, validation that reports every problem with its path | Table tests pass for set A | D2–D6, D29, D30 |
| 2 | Engine | Scan, validate, order, execute, journal, undo | Swaps, case-only renames and conflicts pass on real folders on both OSes, local and network | D7–D9 |
| 3 | CLI | Ordered flags, config file, export/import, JSON output, errors that name the flag or file line | CLI ⇄ config round-trips without loss | D10–D12 |
| 4 | GUI v0 | Mode switcher and the Classic mode, live preview, conflict highlighting, errors shown on the field, export/import | Export then import restores the screen; switching modes keeps the chain | D13–D16, D31 |
| 5 | v1 | Action sets B and C, undo history, installers built and published by local tasks | A release built by the local tasks installs on both OSes | D17–D19, D28 |
| 6 | Flexible UI | Recipe mode (reorderable steps, per-step results), presets; action set D | To be defined from feedback on v0 | — |
| 7 | AI assist, local | Plain-language request → chain; model picker; OS built-in model; llama.cpp package downloaded on demand | A typed request yields a previewable chain on both OSes | D20–D25 |
| 8 | AI assist, remote | Claude, OpenAI, Google AI Studio, Groq, OpenRouter and any server with OpenAI's API, each with the user's own key | A request answered by a service yields a previewable chain; nothing is sent before a key is saved | D22, D32–D34 |

D-numbers are in [decisions.md](decisions.md). Phase 7 can start any time after phase 4.

## Status

| Phase | State |
|---|---|
| 0 Setup | Done: `mise run dev`, `gui`, `gui:browser`, `test`, `test:window`, `check`, `build`, `package`, `test:windows`, `test:linux`, `version`. The [GitHub workflows](../README.md#on-github) run the tests and the window check on macOS, Windows and Linux |
| 1 Protocol | Done |
| 2 Engine | Done and tested on local macOS folders. Open: Windows, real network folders |
| 3 CLI | Done: `brr`, with `actions` and `schema` |
| 4 GUI v0 | Built: the Classic mode and the mode switcher, live preview, conflicts, problems shown on the field, import and export, rename and undo, row selection, system file icons, native context menus, a folder tree that keeps its state across modes. Open: see below |
| 5 v1 | Action sets B and C done (33 actions, 12 tokens). Packaging done: `mise run package` makes a macOS disk image, zips, a Linux package and archives, and checksums. App icon: [the files are built](reference/tooling.md#icons) by `mise run icons` and packaged. Not started: undo history screen, Windows installer, signing, publishing |
| 6 Flexible UI | Recipe mode built: suggested steps, saved recipes, a preview on hover and the names as of one step; covered by the window check. Not built: renaming a recipe, set D |
| 7 AI assist, local | Built: `ai` package, Create Rules with AI… in every mode and the menu bar with a preview in plain words and the config file to copy or save, `brr suggest`, download on request with pinned checksums, a step in the window check. Measured with the Qwen3 models on a Mac ([results](reference/ai.md#test-results)). Open: D23 (download host), and what is listed below |
| 8 AI assist, remote | Built: six services in the picker, a key checked with the service and kept by the system, what is sent and where to shown before a key is saved, a step in the window check ([services](reference/ai.md#services-on-the-internet)). Open: D34 (the CLI). Verified with a real key: OpenAI only, see below |
| 9 Pattern editor | Built: the dialog behind the button of every field for a regular expression, in both modes; the built-in library of 491 patterns; three libraries on the internet that open in the browser; a pattern written by a model; the notice of charges in both AI dialogs; a step in the window check ([how](architecture.md#pattern-editor)). Not verified: a pattern asked of a real model or service, since the tests and the check use stand-ins |

**Not yet verified:**

- **The app window.** `mise run test:window` uses the hidden window on macOS as a person would: real clicks and keys, the context menus and the menu bar (opened unseen, entries chosen), shortcuts, pictures in `dist/check/`. Not automated, so checked by hand: the folder dialog, Cut/Copy/Paste, what Finder does after a menu entry, and Finder's own listing of [the app's service](architecture.md#from-outside-the-window): the check sends the app what Finder sends.
- **Windows.** No Windows machine has been used by hand, and the cross-built binaries have not run. GitHub's Windows machines run the tests and the [window check](reference/tooling.md#dev-loop): the pages in WebView2, the menu bar, a second start that hands its folder to the open window, Command Line Tool…, and the entry in Explorer's menu ([`launch_windows.go`](../platform/launch/launch_windows.go)), written to the registry and started as Explorer starts it. Not run: Explorer showing the entry, real clicks and keys, and, of [`platform_windows.go`](../platform/platform_windows.go), Explorer, the clipboard and Properties.
- **AI assist.** Verified on a Mac: the download of the helper and the small model (414 MB) through the app's own code, checked, unpacked and asked for rules ([how](reference/ai.md#results)); Apple's model, once its terms are accepted. Not verified: Windows; Linux, beyond the helper starting on Ubuntu; the Download button itself in the real window (the check uses a stand-in); the GPU (times are CPU times); macOS signing rules for a downloaded helper; the services on the internet with a real key, except OpenAI, which answers through the app's client ([how](reference/ai.md#services-on-the-internet)); the tests and the check answer in their place; the system's own key store.
- **Linux.** The tests and the window check pass on Ubuntu 26.04 in a container (`mise run test:linux`). The script for the menu of Files is tried with the bindings of Ubuntu 24.04 and 26.04. Not verified: a real desktop (Wayland, KDE), the package's AppArmor profile, the folder dialog, the entry in the menu of Files on a screen. [Linux](reference/tooling.md#linux)
- **Network folders.** Handled by design ([how](reference/safety.md#network-folders)); not tried on a real share.

**Left out of the panels** (controls with no engine counterpart): RegEx v2, reversing a name, copying a part, numbering breaks, filter by regex or length, the JavaScript and character-translation panels.

How to run each task: [README](../README.md).

**Local first:** dev loop, tests, build, packaging and publishing are each one `mise run` task on the Mac; most run on a Linux machine too. No CI or cloud service is required; the [GitHub workflows](../README.md#on-github) call the same tasks. [How](reference/tooling.md#local-first)

## Action sets

33 action types, merged from a survey of 40 renamers: [catalogue](reference/actions.md).

| Set | Actions | Needs | Due |
|---|---|---|---|
| A | The 9 required, with more options (occurrence, whole words, anchors) and tokens in their text fields | — | Phase 1 |
| B | 17 text-only: case, strip, clean, crop, move, swap, rearrange, truncate, pad, renumber, replace list, extension, sanitise, accents, Unicode form, URL decode, reformat date | — | Phase 5; can start after phase 1 |
| C | 7 using file context: numbering, random, add date, add folder name, template, names from a list, old → new pairs | Scan (phase 2) | Phase 5 |
| D | File contents: hashes, type detection, and what photos, songs, videos, documents and fonts say about themselves | A reader per format | Phase 6. **The readers of photos, songs, videos, documents and fonts are built** |

Tokens (`{date}`, `{counter}`) work in every text field. The syntax and `{name}`, `{ext}`, `{counter}` ship in phase 1; the other tokens arrive with their sets.

**Left out as too large:** scripting, online lookups, email and program metadata, and anything that is not a rename. [Why](reference/actions.md#left-out)

## Framework

- **Wails is the choice**, out of five stacks compared with prototypes (kept out of this repo). Two of them are Go: Qt 6 (miqt) and the web UI in a Wails shell. Wails gives about 1.5 s rebuilds, hot reload, Windows builds from the Mac, and no C toolchain. Its controls are web-drawn; native menus and dialogs remain.
- If OS-drawn controls prove necessary, Qt (Go) or wxDragon (Rust) are the fallbacks. The core is unaffected either way.
- **UI modes:** Classic shows every rule in a panel on one screen and Recipe builds the chain one step at a time; users switch between them, and further modes plug in the same way. [How](architecture.md#ui-modes)
- On Windows the window has run only hidden, in the window check on GitHub's machines; D13 depends on a run by hand.

## Read next

- [Decisions](decisions.md): 31 choices and the reasons for them.
- [Architecture and API](architecture.md): protocol, CLI, core API, GUI, UI modes, AI assist.
- Detail: [action catalogue](reference/actions.md), [renamer survey](reference/survey.md), [rename safety](reference/safety.md), [tooling and distribution](reference/tooling.md), [brand and design system](reference/brand.md), [AI options](reference/ai.md).
