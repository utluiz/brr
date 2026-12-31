# Decisions

The choice is in **bold**. Open decisions are marked *open*.

## Principles

- **No GPL components**, so the app can be distributed or sold. See D14.
- **Go where possible**: it is simpler, and garbage collection is not a concern.
- **macOS, Windows and Linux.** Linux is tested on Ubuntu: [what runs where](reference/tooling.md#linux).
- **Works in mounted network folders:** [what that changes](reference/safety.md#network-folders).
- **Local first:** dev loop, build, tests, packaging and publishing all run locally and need no hosted service. The code is on GitHub, in a public repository; its [workflows](../README.md#on-github) call the same tasks: tests on Windows, Linux and other Macs, snapshots, releases.
- **Self-contained:** no dependence on cloud services.
- **Direct download**, not app stores.
- **Tokens in every text field.** See D29.
- **Switchable UI modes**, like a calculator's basic and scientific modes, with room for more. See D31.
- **The app is called brr**, for "Bulk Rename Repeat". No renamer uses the name; other small tools install a `brr` command. Code, programs and the settings folder carry the name; the window is titled "Bulk renaming goes brr". **Pine green (`#1b4135`) is the theme colour.** [Brand and colours](reference/brand.md) · [icon](reference/tooling.md#icons)

**Implemented:** D1–D16, D26 and D29–D31. Only D1 and D13 would be costly to change. [Status](plan.md#status)

## Behaviour

- **After a rename the rules stay set and Rename waits for an edit**, so a prefix is not added twice by accident.
- **A run starts with the rules of the last one and nothing selected**, so nothing is renamed until items are chosen. Also kept: mode, folder, window, tree, view switches. Reset All Rules clears the rules.
- **Only selected items are renamed.** A folder opens with nothing selected; ⌘A / Ctrl+A selects all. Counters number the selected items only.
- **"Show changes only" shows everything while nothing is selected**, so there is something to select.
- **Right click:** files and folders get a native menu of file-manager actions; text fields get cut, copy, paste and select all; other selected text gets copy only. In the list the menu also has Select All. On Windows the entries are the app's own, not Explorer's menu, which needs COM code that cannot be tested from a Mac.
- **Zoom:** ⌘+, ⌘− and ⌘0 as in a browser (Ctrl on Windows and Linux), also in the View menu; kept between runs. Zoomed in a small window, the page scrolls instead of squeezing its fields.
- **Theme:** View → Theme offers System Default, Light and Dark; kept between runs. On macOS the title bar, the menus and the dialogs follow; on Linux the menus do; on Windows the title bar stays the system's.
- **Highlight Changes:** View → Highlight Changes offers By Rule and By Comparing Names; kept between runs. By Rule is exact: it marks what each rule removed (red), added (green), wrote another way (yellow) and moved (purple), and a tooltip names the rule. By Comparing Names marks what the old and the new name do not share.
- **Language:** English, Spanish and Brazilian Portuguese. The app speaks the system's language, and English on a system in any other language, until View → Language picks one; kept between runs. Every text has an id and an explanation for its translators, and each language has one file. [How, and what stays English](architecture.md#gui).
- **The menu bar shows the shortcuts:** Edit → Select All ⌘A and Undo ⌘Z, Actions → Rename ⌘↩, and the rest. As in Finder, Select All and Undo are one entry each: macOS shows a key on one entry only, so they act on a text field, or else on the items and the last rename. Select None is ⇧⌘A. Windows shows Ctrl.
- **What the list highlights:** what a name loses and gains, not every letter two names happen to share. A new name such as `a 4` is marked whole even when the old name holds a 4; small edits are marked letter by letter. [How](../gui/frontend/panels.js)
- **Keys for the modes, and a Window menu:** ⌘1 Recipe, ⌘2 Classic (Ctrl on Windows), listed in that order. Full screen has no key of its own; on macOS it sits with Minimize and Zoom in a Window menu, and View keeps the modes and the page zoom.
- **Columns of the list are resized at the edge between two headings**; a double click on the edge takes the widths back. Kept between runs, the same in every mode.
- **A double click on a folder** opens or folds it in the tree and goes into it in the list.
- **Counters number only the files that reach their step**, in `order_by` order. Width defaults to `auto` (as wide as the largest number).
- **Random names repeat** for the same file and seed, so the preview equals the result.
- Separators default to `_`. The file list shows the first 3,000 rows.
- Controls with no engine counterpart are [left out of the panels](plan.md#status).
- **Downloads:** one macOS disk image for Intel and Apple Silicon, needing macOS 13 or later; Windows as zips for x64 and ARM until an installer exists. The macOS bundle identifier is `br.com.didache.brr`. [Packaging](reference/tooling.md#packaging)

## Core (phases 0–3)

| # | Decision | Choice | Detail |
|---|---|---|---|
| D1 | Core language | **Go.** Every core need has a maintained Go library. The cost against Rust: decoding the action list is hand-written (one small registry) instead of derived | [Go for the core](reference/safety.md#go-for-the-core) |
| D2 | Action scope | **All 33 actions in the catalogue, built in four sets; set A (the 9 required) first.** Per-file context (index, dates, folder) is in the API from the start, so later sets are additive | [catalogue](reference/actions.md) |
| D3 | Regex dialect (becomes part of the protocol) | **`regexp2`**: lookaround and backreferences, as users of renamers expect. `$1` canonical, `\1` accepted. Go's built-in `regexp` has neither | [patterns](reference/safety.md#patterns) |
| D4 | What an action edits by default | **Name without extension**. Per-action `target` overrides. Extension = text after the last dot | [protocol](architecture.md#protocol) |
| D5 | Unit for positions and counts | **Visible characters** (grapheme clusters), not code points | |
| D6 | Matching default | **Case-sensitive**, with `ignore_case` per action | |
| D7 | Name conflicts | **Block the whole batch.** Auto-suffix is opt-in. Never overwrite | [hazards](reference/safety.md#hazards) |
| D8 | Failure mid-batch | **Roll back the renames already done**, rather than stop-and-ask or continue | |
| D9 | What gets renamed | **Files and folders, not recursive, hidden files excluded.** Recursion is opt-in. No moving between folders | |
| D10 | CLI style | **Ordered flags** (`--replace a --with b --add-prefix x`), rather than mini-expressions (`-a 'replace:a=b'`) | [CLI](architecture.md#cli) |
| D11 | CLI default | **Dry-run**; `--apply` executes. Same as f2 and rnr | |
| D12 | Config contents | **Chain plus optional selection rules**, never file lists. Unknown action types are kept but refuse to run | |
| D29 | Tokens such as `{date}` and `{counter}` | **Every text field reads tokens.** Regex fields are the exception, since `{2}` is regex syntax. `{{` writes a literal brace, from version 1 of the protocol. An unknown token is an error on that field | [tokens](reference/actions.md#tokens) |
| D30 | Conditions inside a chain | **`only_if` and `within` on each action.** The chain stays flat and each panel stands alone. Alternative: a filter step that scopes the steps below it | [every action](reference/actions.md#every-action) |
| D26 | Task runner | **mise tasks**: one command per job, and the GitHub workflows call the same tasks. Alternatives: Makefile, just | [local first](reference/tooling.md#local-first) |
| D27 | Windows tests | **GitHub's Windows runners**, through the same tasks. Alternatives: a Windows 11 VM on the Mac, with tests cross-compiled and run over SSH, or a physical PC | [local first](reference/tooling.md#local-first) |
| D35 | Go dependencies | **Vendored**, in `vendor/`: a build downloads nothing and can be repeated without the module proxy. Alternative: the module cache alone, pinned by `go.sum` | [local first](reference/tooling.md#local-first) |

## GUI (phase 4)

| # | Decision | Choice | Detail |
|---|---|---|---|
| D13 | GUI framework | **Wails v3** (Go shell, web UI): fastest dev loop with hot reload, Windows builds from the Mac, stable since October 2026. The trade-off: controls are drawn by the web view, not by the OS. Go alternative: Qt via miqt, closest to native but with ~12 s rebuilds, a C toolchain, harder Windows builds, one main maintainer and LGPL duties | [frameworks](reference/tooling.md#frameworks) |
| D14 | Licence rule | **No GPL components; the app stays free to distribute or sell.** The chosen stack complies. The rule removes Slint's free GPL option and free Windows signing for a closed app; Qt (LGPL) stays legal but adds duties | [licences](reference/tooling.md#licences) |
| D15 | Importing, or switching to a mode, with a chain that mode cannot show (two regex steps, another order) | **Open it as a read-only ordered list** that still previews and applies, rather than reject | [GUI](architecture.md#gui) |
| D31 | UI modes | **Classic (every rule in a panel on one screen, the default) and Recipe (a reorderable list of steps).** The choice is remembered per user, not stored in the chain | [UI modes](architecture.md#ui-modes) |
| D16 | "Copy as CLI command" | **sh and PowerShell; actions only**, no file list | |

## First release (phase 5)

| # | Decision | Choice | Detail |
|---|---|---|---|
| D17 | Undo | **Multi-level history** stored in the app-data folder. *Open:* how long it is kept | |
| D18 | What stays out | **Scripting, online lookups, email and program metadata, copy/move, timestamps and attributes.** Hashes and what photos, songs, videos, documents and fonts hold inside are in (set D). Revisit scripting after v1 | [left out](reference/actions.md#left-out) |
| D19 | Signing | Not required for direct downloads, but unsigned apps meet OS warnings. **macOS: sign and notarise before a public release** (US$99/yr; uploads each release to Apple, the one unavoidable cloud step). **Windows: ship unsigned at first**; buy a certificate on a USB token only if the warnings cost users | [signing](reference/tooling.md#signing) |
| D28 | Release details | *Open:* download host, architectures (Intel Macs, Windows on ARM), auto-update from a self-run host | [packaging](reference/tooling.md#packaging) |
| D36 | How a release starts | **A form, by hand**: Actions → release → Run workflow, with the part of the number that goes up or the number itself (a release candidate is `1.2.0-rc.1`), and notes. Alternative: a job of `ci` that waits for an approval after every push to the main branch; its dialog has a comment and no fields, and every push would wait | [on GitHub](../README.md#on-github) |
| D40 | The CLI on the path | **On request, from the app's menu**, which brings the CLI with it: a link in `/usr/local/bin` on macOS and in `~/.local/bin` on Linux, the CLI's folder in the account's `Path` on Windows. The `.deb` installs it in `/usr/bin`. Alternatives: an installer that does it at install time (none is built for macOS or Windows); a line in the shell's profile, which changes a file of the user's | [the CLI on the path](reference/tooling.md#the-cli-on-the-path) |
| D41 | The app in the file manager's right-click menu | **Each system's own way, owned by what installs the app.** macOS: a service that the bundle declares. Ubuntu: a script of the `.deb`, which Files loads through `python3-nautilus`. Windows: keys of the registry that the app writes when the user asks, as there is no installer. The entry is in the system's language. The app claims no kind of file: one that opens folders can be taken for the file manager. A start that finds the app open hands over its folder and ends | [from outside the window](architecture.md#from-outside-the-window) |

## AI assist (phase 7)

Fixed requirements: a model picker; the OS built-in model listed under its own name when available; llama.cpp as an option that prompts to download; Claude, OpenAI-style APIs and services with a free plan, each with the user's own key.

| # | Decision | Choice | Detail |
|---|---|---|---|
| D20 | How llama.cpp ships | **Helper process downloaded on demand** (llama.cpp's prebuilt programs plus a model), run once per request. No C code in the app's build; memory is freed when it exits. Alternative: link it into the app and download only the model | [AI assist](architecture.md#ai-assist) |
| D21 | Downloadable models | **Offer two: Qwen3 1.7B (1.1 GB) as default, Qwen3 0.6B (0.4 GB) as the small option.** Measured with the app's prompt: 20/24 and 16/24 correct; neither writes patterns reliably, so they are not relied on for regex. Qwen3 4B (2.5 GB) gets one more right for 2.5 times the wait and is not offered | [results](reference/ai.md#results) |
| D22 | What the model sees | **The request, the action schema and about 20 sample names.** A service on the internet gets them only once the user has saved a key for it: the dialog says what is sent and where to before the key is saved, and while the service is chosen | [services](reference/ai.md#services-on-the-internet) |
| D23 | Download source for the AI package | *Open.* Recommended: **mirror llama.cpp and the model on a self-run download host**, with pinned checksums, to stay self-contained; their licences allow it. Alternative: fetch from GitHub and Hugging Face, which saves bandwidth (0.4–1.1 GB per model) but depends on them | [models](reference/ai.md#models) |
| D24 | AI writing new names itself | **Not at first.** Later through an old → new list, so preview and undo still apply | |
| D25 | Windows built-in model | **Defer.** Today only on Copilot+ PCs, and Microsoft plans to replace it in January 2027. Windows users get llama.cpp | [providers](reference/ai.md#providers) |

| D32 | Services on the internet | **One client for OpenAI's chat API** (OpenAI, Google AI Studio, Groq, OpenRouter, any server with the same API) **and Anthropic's own client for Claude**, whose API holds an answer to the schema. Alternative: Claude through its OpenAI-compatible layer, which saves a dependency and is not meant for production | [services](reference/ai.md#services-on-the-internet) |
| D33 | Where API keys are kept | **The system's credential store** (Keychain, Credential Manager), with the service's environment variable where none is saved. Alternative: the settings file, in plain text | [services](reference/ai.md#services-on-the-internet) |
| D34 | Services in the CLI | *Open.* `brr suggest` asks local models only: the network client would take the CLI from 5.9 MB to about 9 MB | |

**Implemented:** D20, D21, D22, D24, D25, D32, D33. **D23 and D34 are open.** [What is built](architecture.md#ai-assist)

Smaller choices in AI assist:

- **llama.cpp runs once per request and exits, not as a server.** Nothing listens on a port and no helper can be left running. It is also what the accuracy test measured. Cost: the model loads on every request (2–8 s on the CPU), and the services on the internet have a client of their own.
- **Downloads come from upstream until D23 is decided:** the helper from llama.cpp's GitHub release b13368, the models from Hugging Face (Unsloth's 4-bit conversions, pinned to a commit). Each is pinned by size and SHA-256 in [sources.go](../ai/sources.go); `ai.Mirror` switches them all to another host.
- **Apple's model is reached through macOS 27's `fm` command**, not a Swift helper. It needs its terms accepted once (`sudo fm license`); until then the picker lists it as "not set up" and says so.
- **Taking a proposal replaces the rules**, like Import, and keeps filters and order. Refining the current rules is not built.
- **Return creates the rules** (Shift+Return for a new line); ⌘K / Ctrl+K opens the dialog.
- **A proposal is shown in plain words:** one sentence for each rule, written by the app from the rule itself and not by the model. No attribute or command. The config file is behind "Config file", with Copy and Save….
- **The model is not told about every rule at once:** measured, that makes the small models worse and every model slower, and a 4B model no better. Every request gets the 17 everyday rules; ten more and nine options come when the request's own words ask for them. Not offered: `swap` and `pad` (`rearrange` and `renumber` do the same), `replace_list`, `unicode_normalize`, and the two that read a list file. [Numbers](reference/ai.md#what-the-model-is-told)
- **The CLI never downloads**: `brr suggest` uses a model the app fetched.
- **Intel Macs get no local model**: llama.cpp publishes no helper for them.
- **A service that bills says so:** "Charges may apply" beside the model, with what a request holds and an estimate of its tokens. [Estimates](reference/ai.md#charges)

## Pattern editor

| # | Decision | Choice | Detail |
|---|---|---|---|
| D37 | Where ready-made patterns come from | **A library built into the app**, generated from the app's own patterns and 13 open-source collections under MIT, BSD, Apache-2.0, CC0 or the Unlicense. Only patterns that the engine reads are kept. Alternative: ask a service at run time, which needs a network and a licence for what it answers | [pattern library](reference/tooling.md#pattern-library) |
| D38 | Libraries on the internet | **Opened in the browser, not asked by the app.** regex101's search answers a program without a key, but its terms forbid use in another product without written permission, and its robots file excludes `/api/`. RegExLib's search wants a cookie, iHateRegex has none to call, and none of the three licenses its patterns. Alternative: search regex101 inside the app, once it gives permission | [pattern editor](architecture.md#pattern-editor) |
| D39 | Patterns from a model | **A request of its own, for any model the user has set up.** Small local models write patterns badly, so the tab serves best with a service; it is offered for all, since the engine checks every answer | [patterns](reference/ai.md#what-to-do-about-patterns) |

**Implemented:** D37, D38, D39.

## User guide

| # | Decision | Choice | Detail |
|---|---|---|---|
| D42 | Where the guide is written | **Once, in `wiki/`, as the wiki of GitHub reads it; the website is built from the same files** with Docusaurus (MIT), which fails on a link, an anchor or a picture that leads nowhere. Alternative: pages written for the website and copied to the wiki, which drift apart | [user guide](reference/tooling.md#user-guide) |
| D43 | When the guide is published | **With a release, by the release workflow:** the website to GitHub Pages and the pages to the wiki, so the guide describes the latest release. A candidate leaves both as they are. Alternative: at every push, which describes what nobody has downloaded | [on GitHub](../README.md#on-github) |

**Implemented:** D42, D43. The two jobs that publish have not run: they need a release.
