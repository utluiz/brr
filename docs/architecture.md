# Architecture and API

**Built:** core, CLI, panels, GUI, [AI assist](#ai-assist) with local models and services on the internet, and the [pattern editor](#pattern-editor) ([status](plan.md#status)). Open choices are in [decisions.md](decisions.md).

## Shape

One Go module. Only `cmd/brr-gui` imports Wails, `platform`, and through `gui` the network client and `ai/claude`, so the CLI binary stays small (under 6 MB).

```
core/              protocol types, actions, preview, validate, order, execute, journal
cmd/brr/           CLI: flags or config file → core
panels/            panel state ⇄ chain (no GUI dependency)
gui/               session and JSON API over core and panels; one page per UI mode
platform/          what only the OS knows: file icons, apps that open a file, file manager, clipboard, where secrets are kept
platform/launch/   how the app is reached from outside its window: the entry of the file manager's menu, the start of the app by the CLI
cmd/brr-gui/       Wails shell: window, menu bar, context menus, folder dialog
ai/                plain-language request → chain, by a model on this computer or a service on the internet; optional, core does not import it
ai/claude/         Claude, through Anthropic's Go client
```

1. **The chain is the single source of truth.** GUI state, CLI flags and config files are three notations for the same data model: see [Interoperability](#interoperability).
2. **Preview is pure.** Computing and validating new names does no I/O, so the GUI can run it on every keystroke.
3. **I/O only at the edges:** `Scan` reads the disk; `Prepare` reads what tokens need from inside the selected files (song tags, photo data, document titles, the page numbers of scanned pages); `Apply` writes the disk, through a journal.
4. **A new action is one file plus one registration line.** Decoding, schema and CLI flags are driven by that registry.
5. **The engine is the only validator.** It returns every problem at once, each tied to the element of the model that caused it: see [Validation and errors](#validation-and-errors).

## Interoperability

Every notation converts to and from the data model, and never directly to another notation.

```
GUI panels   ⇄ ┐
CLI command  ⇄ ├─ data model (the chain) → engine
Config file  ⇄ ┤
AI request   → ┘
```

| Notation | Into the model | Out of the model | What is lost |
|---|---|---|---|
| Config file (YAML, JSON) | `Load` | `Save` | Nothing; comments are not kept |
| CLI command | `FromArgs` | `ToArgs` | Nothing |
| GUI panels | `ToChain` | `FromChain` | Nothing if the panels can show the chain; otherwise it opens as a read-only list (D15) |
| AI request | provider | — | One-way |

- **Export and import are two hops through the model.** GUI → command is `ToArgs(ToChain(panels))`; command → GUI is `FromChain(FromArgs(args))`. Three codecs cover all six directions, and a new [UI mode](#ui-modes) adds one.
- **In the model:** the actions, including switched-off ones with their values, and the selection rules. **Not in the model:** the file list, run options (`--apply`, `--json`) and window state.
- **A panel that is off and empty emits nothing.** One that is off but filled in emits a step with `enabled: false`, so its values survive a round trip.
- **Output is canonical:** only non-default fields are written, so the same chain always gives the same text.
- **Pasted commands are text, not arguments,** so import undoes shell quoting for sh and PowerShell (D16).
- **Tested as a property:** for any model, decoding what a codec encoded gives the same model back.

## Protocol

```yaml
version: 1
actions:
  - type: replace
    find: "IMG_"
    with: "Photo_"
    ignore_case: true
  - type: regex
    pattern: '(\d{4})-(\d{2})'
    with: "$2-$1"
    target: full
  - type: add_prefix
    text: "2026_"
  - type: remove_chars
    count: 3
    from: end
    enabled: false
```

- `type` is snake_case; the CLI flag is the same name in kebab-case.
- Every action accepts `enabled` (default `true`), `target: name | extension | full` (default `name`, the name without its extension), and the conditions `only_if` and `within`.
- Attributes are flat scalars, so any action can be written as flags. The one exception is the pair list of `replace_list`.
- Text fields read `{tokens}`; `{{` is a literal brace. Regex fields do not. See [tokens](reference/actions.md#tokens).
- Optional top-level `select` (filter rules), `order_by` and `group_by_stem`: see [engine options](reference/actions.md#engine-options-not-actions). File lists are never in the config.
- Unknown fields are an error. An unknown `type` survives load and save but refuses to run.
- JSON is the same structure. A JSON Schema is generated from the types (`brr schema`).

Action types and attributes: [catalogue](reference/actions.md) (33 types in four sets).

## CLI

```sh
# Dry-run by default. Flag order is chain order.
brr --replace IMG_ --with Photo_ --ignore-case \
        --add-prefix 2026_ -- *.jpg

brr -c job.yaml --apply -- *.jpg     # run a config file
brr -c job.yaml --print cli          # config → command
brr --add-suffix _old --print yaml   # command → config
find . -name '*.txt' -print0 | brr -0 --files-from - -c job.yaml --json
```

- `--<type> <value>` starts an action; the flags after it modify only that action.
- `--print cli|yaml|json` is what the GUI's export and import use.
- `--json` emits one JSON object per line, for scripts and other UIs. Its `type` says what the line is: `item` (a file: `from`, `to`, `changed`, `issues`), `problem` (the chain or the file list is wrong; with its `origin`), `rename` (what `--apply` did: `renamed`, `journal`) or `undo` (what `brr undo` did: `renamed`, and the `items` and `started` of the run it put back).
- Exit codes: `0` ok, `1` failed part-way, `2` bad usage or config, `3` conflicts (nothing changed).
- `brr gui [FOLDER]` opens the app's window on a folder, the shell's own if none is named, as `open .` opens Finder: [from outside the window](#from-outside-the-window).

Parser: hand-written over the action registry (the grammar is regular, about 100 lines), so flag order is kept by construction. [Prior art and alternatives](reference/safety.md#prior-art).

## Core API

```go
type Protocol struct {
    Version     int
    Select      *Select         // filter rules; optional
    OrderBy     string          // name | modified | created | size; "-" reverses
    GroupByStem bool            // a.jpg and a.xmp get the same new name
    Actions     []Step
}
type Step struct {              // fields every action accepts, plus the action itself
    Enabled bool
    Target  Target              // name | extension | full
    OnlyIf  string              // regex: other files skip the step
    Within  string              // regex: the step edits only what it matches
    Action  Action
}
type Action interface {         // one struct per type: Replace, Regex, AddPrefix, …
    Type() string
    Compile() (Transform, []Problem)   // checks the attributes and returns the edit
}
type Transform func(text string, ctx *FileCtx) (string, error)
type FileCtx struct { Entry *FileEntry; Index, Total int; Stem, Ext string }

func Register(help string, newAction func() Action)   // attributes come from the struct's tags

func Validate(p *Protocol) []Problem                  // every problem in one pass; pure
func Compile(p *Protocol) (*Chain, []Problem)
func (c *Chain) Prepare(ctx context.Context, in *Input)  // reads file contents that tokens ask for; call it before Preview
func (c *Chain) Preview(in Input) Plan                // pure; the only way to run a chain
type Input struct { Files []FileEntry; Selected []bool }  // Selected nil = all; the others keep their names
type PlanItem struct { Dir, From, To string; Issues []Problem }

func Scan(ctx context.Context, opts ScanOptions) (Input, []Problem)
func Order(plan *Plan) []Op                           // rename steps, with temporary names for swaps
func Apply(ctx context.Context, plan *Plan, opts ApplyOptions) ApplyReport
func Undo(ctx context.Context, journalPath string, opts ApplyOptions) ApplyReport

// Codecs: each notation converts only to and from the model.
// Decoders also return Origins: where each element of the model came from.
func Load(r io.Reader, f Format, name string) (*Protocol, Origins, []Problem)   // YAML or JSON → model
func Save(w io.Writer, p *Protocol, f Format) error   // model → YAML or JSON
func FromArgs(args []string) (*Protocol, Origins, []Problem)       // flags → model
func ToArgs(p *Protocol) []string                     // model → flags
func FromCommandLine(text string, sh Shell) (*Protocol, Origins, []Problem)  // pasted command → model
func ToCommandLine(p *Protocol, sh Shell) string      // model → command quoted for sh or PowerShell
func Schema() []byte                                  // JSON Schema of the protocol
```

- **An action is a struct with tags.** `ren:"find,primary,required,tokens"`, `enum`, `default`, `min`, `max` and `help` drive decoding, flags, the schema and `brr actions`.
- **One preview is one run.** Counters, random names and list rows live in a run state shared by its files, so a chain cannot be run on one name alone.
- **A preview can say what every step did to every character.** With `Input.Track`, each character of a name is followed through the steps: an action reports the pieces it kept, moved, wrote another way and added, and a step that reports nothing is compared with the text it was given. An item that changes then carries `FromMarks` and `ToMarks`: the two names in runs that are kept, removed, added, changed or moved, each with the step that did it. [trace.go](../core/trace.go)
- `Scan` and `Apply` take a context: a slow network folder can be cancelled.

## Pipeline

| Stage | Input → output | Pure |
|---|---|---|
| scan | folders, filters → file snapshot | no |
| prepare | selected files → what they hold inside (tags, photo data), only when a token asks | no |
| transform | name + chain → new name | yes |
| validate | snapshot + new names → issues per file | yes |
| order | valid changes → ordered steps, with temporary names for swaps | yes |
| execute | steps → results, journal written first | no |

Hazards and the ordering algorithm: [rename safety](reference/safety.md).

## Validation and errors

**The engine is the only validator.** It checks the whole model in one pass and returns every problem, not just the first. Front ends display them.

```go
type Problem struct {
    Code     string          // stable identifier: "regex.invalid", "field.required", "name.duplicate"
    Severity Severity        // error or warning
    Path     string          // element of the data model, as a JSON Pointer: "/actions/2/pattern"
    ID       string          // the sentence: "problem.field.required"; another language's words are found by it
    Message  string          // plain English, ready to show
    Params   map[string]any  // the values in the message, so a UI can rephrase or translate it
    File     int             // index of the file concerned, or -1 when it is about the config
}
type Origins map[string]Origin   // model path → argument index, file line and column, or UI field id
```

| Front end | Maps `Path` back through | Shows |
|---|---|---|
| CLI flags | Argument positions recorded by `FromArgs` | The offending flag and value, then the message |
| Config file | Line and column recorded by `Load` | `job.yaml:7:14: …` |
| GUI panels | Field ids recorded by `ToChain` | The field highlighted, with the message beside it |
| AI | The path itself | Sent back to the model for one retry |

- **Three layers, one shape:** decoding (syntax, unknown type or field), validation (bad regex, missing or out-of-range value) and the rename plan (collisions, illegal names). All are `Problem`s.
- **No rules duplicated in front ends.** Validation is pure and fast, so the GUI calls it on every edit. The pages only set simple widget limits (a minimum, a list of choices); the JSON Schema carries the same limits for other UIs.
- **Codes are stable**, so tests, documentation and exit codes can rely on them.
- `--json` prints the same structure with the origin attached.

## GUI

```
page (HTML, CSS, JS; no build step) ⇄ JSON over /api/ ⇄ gui.App (session) → panels, core
```

- **The session is in Go** (`gui.App`): chain, folder, cached scan, selection, plan, undo journals, settings. Pages hold no rename logic.
- **Kept between runs**, in the state folder. `settings.json`: mode, folder, window size and place, the tree (open folders, width, scroll), the list's column widths, "Show changes only", the import/export notation, the zoom. `rules.json`: the chain, as a config file the CLI runs too. Pages post their layout to `/api/layout`; the shell saves the window's place; the session saves the chain when it changes. **Not kept:** the selection.
- **Only selected items are renamed.** The selection is part of the session, so every mode shows the same one, and it follows the files through a rename and its undo. Rows are named by an id that holds for one reading of the folder.
- **The list follows the folder.** While the window is on show, the page asks `/api/changed` every two seconds, and at once when the window gets the keyboard; a folder that is slow to read is asked less often, and none is while the window is out of sight. The session reads the folder as the list did, outside its lock, and compares the two readings: names, sizes and dates. When they differ the page asks for the list again, and for the tree when a folder came or went. A reading and a rename by the app take turns, because Windows does not rename a folder that is open. The folder is read, not listened to: file events hold a handle for each file on macOS and say nothing on many network folders. View → Refresh also reads the tags of the songs again. [watch.go](../gui/watch.go)
- **Icons and context menus are the system's.** `/api/icon` serves the OS icon of a file type (a built-in one where there is none); a right click posts to `/api/menu` and the shell opens a native menu. Neither OS lets an app show its file manager's own menu, so [the app supplies the entries](../cmd/brr-gui/menus.go).
- **Zoom is the web view's own**, so a page lays out again as in a browser: View → Zoom In, Zoom Out, Actual Size, or ⌘+ ⌘− ⌘0 (Ctrl on Windows), 50% to 200%. Zoomed past what the window can show, the page keeps its smallest size and scrolls. [zoom.go](../cmd/brr-gui/zoom.go)
- **A theme is the stylesheet, served for it.** `/theme.css` is written for the theme that is kept (system, light or dark), and the page reads it again when View → Theme changes. On macOS the app's appearance is set too, so the title bar, menus and dialogs follow. [themes.go](../gui/themes.go)
- **What changes in a name is marked by rule, or by comparing.** View → Highlight Changes. By Rule shows the engine's marks: what a rule removed, added, wrote another way and moved, each in [its colour](reference/brand.md#design-system), with the rule in a tooltip. By Comparing Names compares the old name with the new one in the page, which can only mark what goes and what arrives, and guesses where the two share letters. Kept between runs. [highlight.go](../gui/highlight.go)
- **Every text is a message with an id**, written where it is used: the id, the English words, and what the text is, for whoever translates it. A page names the message of an element with `data-i18n="id: what it is"`; a script writes `t({ id, defaultMessage, description })`, the session `say(id, words, what it is, values…)`, the shell's menus `tr(…)`, and the engine a `core.Message` in each problem. Values are named: `{name}` in the words. A page loads again when the language changes. [locale.go](../gui/locale.go), [shell.js](../gui/frontend/shell.js)
  - **One file per language, by id.** [`es.json`](../gui/locales/es.json) and [`pt-BR.json`](../gui/locales/pt-BR.json) hold the words of each message under its id. [`en.reference.json`](../gui/locales/en.reference.json) is the reference for translators, each message's English words and explanation; `mise run messages` writes it from the code, never a hand, and the app does not load it. A new language is one more file and an entry in `gui.Languages`.
  - **Nothing is looked up by its English words.** A problem carries the id and the values of its message (`Problem.ID`, `Problem.In`), and the window says it in its language from those. A reason inside a problem (why a value cannot be read, what it must be) is a message of its own, a `core.Phrase` with a `reason.` id, said in the language with the problem. `Problem.Code` stays the kind of the problem; several messages share one. The words of the lists (actions, tokens, modes, themes, date formats) take their id from their place in the list: [messages.go](../gui/messages.go).
  - **A text that is no message, an id with two texts, a missing translation, or an `en.reference.json` that is not what the code says fails a test**, which reads every message where it is written: [locale_test.go](../gui/locale_test.go).
  - **Stays English:** the CLI, config files, token and attribute names, what the system or a model says inside a message, the sentences and model notes of AI assist, and the window title. The system's own parts (file dialogs, the entries macOS adds to menus) follow the system's language, and so does [the app's entry in the file manager's menu](#from-outside-the-window).
- **Every field has a name that a screen reader can say**: its label, tied to it with `for` and `id`, so a click on the label goes to the field; or an `aria-label` where no label is on show. A field without a name fails [a test](../gui/labels_test.go) of the pages, and the window check, which also looks at the fields a script makes.
- **One Edit menu for whatever has keyboard focus**: Select All ⌘A and Undo ⌘Z act on a text field, or else on the items and the last rename. The menu bar shows every key; on Windows it only shows them, and the page handles the key. [Why](../cmd/brr-gui/keys.go)
- **The Window menu is the system's** (macOS only): the app gives it Minimize, Zoom, Enter Full Screen and Bring All to Front, and macOS adds its own entries for placing the window. [keys.go](../cmd/brr-gui/keys.go)
- **The About screen is a page too.** The About entry (application menu on macOS, Help on Windows) opens a dialog of the shared shell: the logo (`/logo.svg`, the icon's artwork), the title, the version and the time of the build (ISO, UTC) (`/api/about`). [Brand](reference/brand.md)
- **Check for Updates… asks GitHub, and only when chosen.** The entry sits next to About. The session asks GitHub's web site for the page of the repository's latest release (`/api/update`), as a browser would: the answer sends on to that release's page, whose address ends in its tag. The tag is compared with the program's version, a release candidate before its release; the dialog says which is later, and its button opens the release page in the browser. GitHub's API is not asked: it answers a network address sixty times an hour, which an office behind one address uses up. The request names the repository alone. Nothing is downloaded or installed. [update.go](../gui/update.go)
- **Command Line Tool… puts the CLI on the path, and only when asked.** The entry sits near About when the app has the CLI with it. Its dialog says how the tool stands (`/api/cli`), what Install does, and the command that does the same by hand; Remove takes it back. Each system has its own way: [the CLI on the path](reference/tooling.md#the-cli-on-the-path). [cli.go](../gui/cli.go), [clitool](../platform/clitool/clitool.go)
- **One `http.Handler` serves pages and API.** The Wails window, a browser (`brr-gui --serve`, for development) and the tests all use it, so the GUI is tested without a window.
- **It never redirects.** The window's web view shows a redirect's body instead of following it, so pages are addressed directly (`/modes/<id>/`) and `/` is a page that moves on by itself. Wails serves only its own script, `/wails/runtime.js`.
- **`brr-gui --check`** runs the pages in a hidden web view and uses them, on macOS with real clicks, keys and menus: the test for everything a browser does not show. [How](reference/tooling.md#dev-loop).
- **Every edit is one call:** the page posts its panel state and gets back the preview and the problems, each with the id of the control that caused it.
- **Tokens complete as they are typed.** A `{` in a text that reads tokens lists them at the cursor. The tokens and the fields that read them come from the engine with the state (`tokens`, `token_fields`); the pages list neither. [tokens.js](../gui/frontend/tokens.js)
- Panels are a projection of the chain: `panels.ToChain(state)` and `panels.FromChain(chain) (state, ok)`, in Go and tested. One panel can emit several actions (Add = prefix + insert + suffix); the order is in [`panels/slots.go`](../panels/slots.go).
- Import: paste a command (sh or PowerShell), YAML or JSON. Export: the same three.
- A chain the panels cannot show opens as a read-only ordered list that still previews and applies. That list is the starting point for the Chain mode.
- The list shows the first 3,000 rows; the counts and the rename cover every file.
- **A scanned page takes its page number from its picture.** `{page.number}` makes `Prepare` read the selected pictures: every one with the system's quick reading, and the ones left in doubt with its careful one. Which number of the margins is the page number is the engine's to say ([page.go](../core/page.go)), and it makes none up. The session keeps what was read by path, size and date ([pages.go](../gui/pages.go)): a picture is read once, and again when its file changed, on Refresh, and after another folder was open. On macOS the reader is Vision ([text_darwin.go](../platform/text_darwin.go)), and its careful readings are made by a process of their own, `brr-gui --read-text` ([text.go](../cmd/brr-gui/text.go)). Where the system has no reader, the pages do not offer the token.
- **What takes a while shows the loader:** the app's mark, its files lit one after the other. A call that makes the list or changes the files shows it once the answer is 0.4 seconds late. `/api/working` says what the session is busy with and how far it is, and `/api/working/stop` ends a reading of pictures; neither waits for the session ([working.go](../gui/working.go)).
- **Rename is tied to the preview it was computed from:** a stale revision is refused.

[API routes](../gui/api.go) · [dev loop](reference/tooling.md#local-first)

### From outside the window

The app opens on a folder that another program names. A file stands for the folder that holds it.

| From | How |
|---|---|
| A shell | `brr-gui FOLDER`, or `brr gui [FOLDER]`: the CLI starts the app that came with it: the one that holds it or lies beside it, or else the one the system knows |
| Finder | **Rename with brr** in the right-click menu and in Finder → Services, for files and folders: a service that the bundle's `Info.plist` declares and the app answers. `open -a brr FOLDER` does the same |
| Files (Nautilus) | **Rename with brr** in the right-click menu, for the items selected and for the folder shown: a script of the `.deb`, which Files loads through `python3-nautilus` when it starts. The package recommends that package |
| Explorer | **Rename with brr** in the right-click menu of a file, a folder and a folder's window (under "Show more options" on Windows 11), once File → Show in Explorer's Right-Click Menu is on. There is no installer, so the app writes the entry itself, in the user's part of the registry. A CLI that was downloaded alone finds the app by that entry |

- **One window.** A start that finds the app open hands its folder to that window, which comes to the front, and ends. A run from source is another app, and leaves the installed one alone.
- **The command line is the program's own.** On a Mac, AppKit is told to leave it alone: it would hand the app any value that is a path, such as the folder of `--shots`, as the folder to show.
- **The app claims no kind of file,** in the bundle or in the desktop entry: a desktop can take an app that opens folders for its file manager.
- **The entry is in the system's language,** whatever View → Language says: the system shows it, not the app. Its words are a message like any other ([entry.go](../gui/entry.go)). The bundle carries them for Finder, the script for Files, and for Explorer the app writes those of the day the entry is added. A system in a language the app does not have shows English; macOS first tries the next language the user prefers.

[arrive.go](../cmd/brr-gui/arrive.go) · [launch](../platform/launch/launch.go) · [the service](../cmd/brr-gui/service_darwin.go) · [the script](../tools/pack/linux.go)

## UI modes

The GUI has switchable modes, like a calculator's basic, scientific and finance modes. **Each mode is another way to edit the same chain.**

| Part | Owner | On a switch |
|---|---|---|
| Chain, file list, preview, problems, undo history | Session (`gui.App`) | Untouched |
| Layout and controls | The mode's page, `gui/frontend/modes/<id>/`, built from shared scripts | Replaced: the window loads the other page |
| Chain ⇄ controls | A projection, in Go and tested | `FromChain` runs on the current chain |

- **Nothing converts mode to mode.** A switch goes through the chain, as export and import do.
- **A mode never drops a step.** A chain it cannot show appears as a read-only ordered list that still previews and applies (D15).
- **A new mode is one folder plus one entry in `gui.Modes`.** Classic uses the `panels` projection and [`panels.js`](../gui/frontend/panels.js); a mode with other controls adds its own projection.
- **Recipe uses the `steps` projection: the chain itself.** The page gets the chain as the JSON of a config file plus the engine's catalogue (`/api/actions`) and sends the chain back (`/api/chain`), so it shows any chain. A step that only lacks a value waits, switched off, instead of blocking the others. [`gui/steps.go`](../gui/steps.go), [`recipe.js`](../gui/frontend/modes/recipe/recipe.js)
- **Suggested steps come with the preview.** They are guessed from the selected names (a shared start or end, uneven numbers, dates, case, spaces) and kept only if the engine says they change a name and break none. A suggestion never undoes a step. [`gui/suggest.go`](../gui/suggest.go)
- **A saved recipe is a config file**: `recipes/<name>.yaml` in the state folder. The CLI runs it with `-c`, and a config file put there shows up as a recipe. Using one sends its chain like any other edit; the preview names the saved recipe that the chain matches. [`gui/recipes.go`](../gui/recipes.go)
- **A glimpse tries steps without taking them.** While the pointer rests on an action, a suggestion or a saved recipe, `/api/glimpse` says which names would differ from the list's. The session, its plan and what Rename does stay as they are. [`gui/glimpse.go`](../gui/glimpse.go)
- **The names as of one step are a glimpse too.** Recipe asks for the chain cut after that step: resting the pointer on a step's result shows them, a click keeps them shown, and Rename waits meanwhile, as it gives the final names.
- **One design system for every mode.** [`theme.css`](../gui/frontend/theme.css) holds the colours, the type, the sizes and the parts (field, button, panel, tree, list, popover, dialog); a mode's stylesheet only lays them out. [Design system](reference/brand.md#design-system)
- The switcher is in the View menu (⌘1 Recipe, ⌘2 Classic; Ctrl on Windows) and the toolbar. Either one has the page make the switch: it saves the layout that is not saved yet, then goes. The choice is remembered per user and is not part of the chain.
- Built: **Classic** (every rule in a panel on one screen, the default) and **Recipe**, the chain of phase 6: a palette of actions, steps added with one click, options shown only on the step being worked on.

## AI assist

The model is one more front end: it turns a plain-language request into a chain. **It never renames anything** (D24), so preview, conflict checks and undo are unchanged. The model runs on this computer, or is a service on the internet used with a key of the user's own.

```
request + up to 20 sample names + the menu of actions → model (JSON held to a schema)
    → the engine validates → proposal → preview → the user takes it, or not
```

- **In the app:** File → Create Rules with AI… (⌘K / Ctrl+K), and a "Create with AI…" button in every mode. The dialog holds the request, the model picker and the preview: each proposed rule as a sentence in plain words ("Remove the first 3 characters."), and old → new names for the selected items (all items when none is selected), with conflicts marked. No attribute or command is shown.
- **The config file is one click away.** "Config file" under the names opens the same rules as YAML, with Copy and Save… (the system's dialog; a name ending in `.json` gets JSON). Saving changes nothing in the session.
- **The sentences come from the engine's registry, not from the model** ([describe.go](../ai/describe.go)): every action has one, and every attribute that is set shows in it, so a rule cannot do what its sentence leaves out. A test sets each attribute of each action in turn to check that.
- **Nothing changes until "Use These Rules".** A proposal is only tried, like a hover preview. Taking it imports its chain: it replaces the rules and keeps the filters and the order. Discard or Close drops it.
- **The engine is the only validator.** An answer is loaded and compiled like a config file. One with errors goes back to the model once, with the engine's messages; a second failure is reported in words. Only `actions` are taken from an answer.
- **A first answer is tried on the sample names.** An action that looks for a text or a pattern and finds it in none of them goes back to the model once: most often it holds a pattern where exact text is read, or comes after the action that took its text away. The first answer stays the result where the second has errors, finds less or cannot be had. Actions that tidy (`case`, `clean`, `sanitize`, `strip`) are left alone: tidy names give them nothing to change. A model is asked twice at most for one request. [Numbers](reference/ai.md#answers-tried-on-the-names)
- **The model picks from a menu, purpose-built actions first, `regex` last** ([prompt.go](../ai/prompt.go)). Every request gets the same 17 actions, one line each, and six worked examples. Ten more actions and nine more options come only when the words of the request ask for them, each with its own example: "accents" brings `transliterate`, "three digits" `renumber`, "except the letters" the option of `strip` that keeps a kind of character. An option brought in this way must be given in the answer.
- **Why not tell the model everything:** measured, no model on this computer does better with the whole menu, the small ones do worse, and every one takes two to four times as long. [Numbers](reference/ai.md#what-the-model-is-told)
- **A service is told everything.** Its model gets the full prompt: the whole menu, `only_if` and `within`, why the order of the actions decides the result, how a pattern is written, common patterns and every example. A server of the user's own keeps the short one. [Numbers](reference/ai.md#what-a-service-is-told)
- **CLI:** `brr suggest "request" [FILE...] [--in FOLDER] [--model ID] [--print yaml|json|cli]` prints the chain, and says each rule in plain words on the error stream; `brr suggest --models` lists the models. It never downloads, and asks models on this computer only.

| Picker entry | Offered when | First use |
|---|---|---|
| Apple Intelligence | macOS has the `fm` command (macOS 27) | No download. Until it is set up (its terms accepted once with `sudo fm license`, Apple Intelligence on) it is listed as "not set up": choosing it says what is missing and what to do, with a Check Again button |
| Qwen3 1.7B, Qwen3 0.6B (run by llama.cpp) | Apple Silicon Macs, Windows and Linux on x64 and ARM | The dialog names the size and the hosts; a click on Download fetches helper and model, checks their SHA-256, and the model is ready. A downloaded model that is chosen says what it takes on the disk, and Delete Model… removes it after a second click; the helper goes with the last model ([assist_delete.go](../gui/assist_delete.go)) |
| Claude, OpenAI, Google AI Studio, Groq, OpenRouter, Another server | Always, under "With a key of your own" | The dialog says what is sent and where to, and asks for a key; Get a Key… opens the service's page in the browser. The key is checked with the service, then kept by the system. Another server asks for its address and its model instead. The field for the model offers at most ten of the service's models, the ones that write text and are not on their way out; any other can be typed |

```go
type Provider interface {
    Info() Info                               // id, name, a note for the picker
    Status() Status                           // Ready | NeedsDownload | NeedsKey | Unavailable, and what a download holds
    Install(ctx, progress) error              // download, verify, unpack
    Complete(ctx, Prompt) (string, error)     // messages + JSON Schema → the model's text
}
func Suggest(ctx, Provider, Request) (*Suggestion, error)   // prompt, validation, one retry: the same for every provider
func Providers(dir string, fetch Fetcher) []Provider         // the models on this computer
func Remote(send Send, keys Keys) []Provider                 // the services that share OpenAI's API; claude.New adds Claude
```

- **llama.cpp runs once per request and exits** (its `llama-completion` tool, build b13368). Nothing listens on a port and nothing stays in memory; the price is loading the model each time. [Why not a server](decisions.md#ai-assist-phase-7)
- **Downloads are pinned** by URL, size and SHA-256 in [sources.go](../ai/sources.go), fetched over HTTPS only, and kept in `ai/` of the state folder (`BRR_AI_DIR` overrides). `ai.Mirror` points them all at another host (D23, open).
- **Apple's model is reached through `fm`**, with no Swift helper. It reads Apple's own kind of schema (named types, `x-order`), which [apple.go](../ai/apple.go) writes from the app's. Measured on macOS 27.2: [results](reference/ai.md#results).
- **A service sees the request and the names only once the user has saved a key for it** (D22). The dialog says what is sent, and where to, where the key is asked for and again beside the picker while the service is chosen. A service is offered first only if it was used last.
- **One client serves OpenAI, Google AI Studio, Groq, OpenRouter and any server with the same API** ([remote.go](../ai/remote.go)); Claude goes through Anthropic's own client ([claude.go](../ai/claude/claude.go)). A request that a service refuses for a detail is sent again without it. [How](reference/ai.md#services-on-the-internet)
- **Keys are kept by the system** ([keys.go](../platform/keys.go)): the Keychain, the Credential Manager or the desktop's keyring on Linux, never the settings. The model chosen for a service, and the address of a server of the user's own, are in the settings.
- **`ai` has no network code.** The app hands it a downloader and a sender ([assist_remote.go](../gui/assist_remote.go)), so the CLI gains only 0.5 MB. No C code enters the app's build.
- **Not built:** refining the current rules instead of replacing them; AI writing names itself (D24).

Options, model sizes and open risks: [AI options](reference/ai.md).

## Pattern editor

A field that takes a regular expression has a small button with three dots after it. It opens a dialog that holds the pattern, tries it on the names of the folder as it is typed, and offers three ways to a pattern. **Nothing changes until "Use This Pattern"**, which writes the pattern into the field as if it had been typed there.

- **The try is the engine's** ([pattern.go](../core/pattern.go)). The dialog marks what the pattern finds in each name, on the part of the name that the field's rule works on, for the selected items, or for every item when none is selected, and says how many capturing groups the pattern has. A pattern that the engine cannot read says why and cannot be taken.
- **Library:** 491 ready-made patterns built into the app (124 KB), searched by word as they are typed ([regexlib.go](../regexlib/regexlib.go)). 91 are the app's own, written for file names; the others come from 13 open-source collections. The engine reads every one of them. Titles and descriptions are in English only. [Sources and licences](reference/tooling.md#pattern-library)
- **Online:** regex101, RegExLib and iHateRegex open in the browser, on their own search page, with the words typed. The tab says where the words go. The app itself asks these sites nothing (D38).
- **AI:** a model writes the pattern from a request in plain words. The models, the keys and the settings are those of Create Rules with AI, and both dialogs open on the model that was asked last. The engine reads the answer and tries it on the sample names; one that fails goes back to the model once. The model's explanation stands under a label that says whose words they are. [The request](reference/ai.md#what-to-do-about-patterns)
- **"Charges may apply"** shows beside the model, in both AI dialogs, while the chosen model is a service that bills its use: not for a model on this computer, nor for a server on it. Under the pointer, or after a click, it says what a request is made of and about how many tokens it takes. [Estimates](reference/ai.md#charges)
- **In Classic** the button is hidden while Simple is on: the field takes wildcards then.
- Code: [regex.go](../gui/regex.go), [regex_online.go](../gui/regex_online.go), [regex.js](../gui/frontend/regex.js), [ai/pattern.go](../ai/pattern.go).
