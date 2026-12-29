# Brand

**brr** stands for "Bulk Rename Repeat". The title of the window and of the About screen: **Bulk renaming goes brr**.

**See it all in one picture:** [design-system.png](../design/design-system.png) has the icon, the colours, the controls and every mode, in light and in dark. It is a picture of [a page](../design/index.html) that uses the app's own stylesheets; [how to take it again](../design/snapshot.swift).

## Colours

Taken from the icon ([`icon.svg`](../../assets/icon/icon.svg)). **Pine is the theme colour.** The pages use them: pine is the accent, mint on a dark page.

| Name | Value | In the icon | For a theme |
|---|---|---|---|
| **Pine** | `#1b4135` | Background, middle | The brand colour: accent, and the name in text on a light page |
| Pine light | `#25564a` | Background, top | Hover, raised surfaces |
| Pine dark | `#132f26` | Background, bottom | Pressed, borders |
| **Cream** | `#f4efde` | The b and the files | Text and marks on pine |
| Cream shade | `#c9c3ab` | The folded corner of a file | Quieter marks on pine |
| Mint | `#7cc7ae` | Not in the icon | Stands in for pine on a dark page |

- **Contrast:** pine on white 11.3 : 1, cream on pine 9.8 : 1, mint on a dark page (`#1e1e1e`) 8.4 : 1. Pine on a dark page is 1.5 : 1, unreadable: hence mint.
- **Texture:** matte with a fine grain, like painted plaster. The icon makes it with three noise filters; flat pine is right everywhere else.

## Design system

All of it is one file, [`theme.css`](../../gui/frontend/theme.css), which every mode's page loads first. **No other stylesheet names a colour, a font or a corner**: a mode lays the parts out and adds only what it alone has.

| | Tokens | |
|---|---|---|
| Colour | `--bg` `--bg-2` `--bg-3`, `--text` `--text-2`, `--line` `--edge`, `--accent` `--accent-2` `--on-accent`, `--sel`, `--accent-edge`, `--mark`, `--ok`, `--danger`, `--change`, `--move` | Light and dark. Every pair that carries text is 4.5 : 1 or more |
| Type | `--font`, `--mono`, `--size` (12px), `--size-s`, `--size-l` | The system's font |
| Size | `--h` (22px), `--h-2` (26px), `--arrow` (10px), `--s-1` to `--s-3` (4, 8, 12px) | A field or a row; a button that acts or a chip; the arrow that opens and folds; the gaps |
| Corner | `--r-1` to `--r-4` (4, 6, 8, 12px), `--r-pill` | A row, a control, a panel, a dialog |

- **The parts are defined once:** field, button, panel, tree, list, footer, popover, dialog. A `<button>` with no class is a plain button and `class="primary"` the one that commits; text fields, number fields and selects are fields.
- **The arrow that opens and folds** is two lines that meet (`--chevron`), drawn at `--arrow`. It points at what is folded and turns down when that opens: a folder of the tree, a step, a `<summary>`. On the button of a list to pick from it points down. On the heading the list is ordered by it points up or down.
- **A field says what it reads** at its end (`.reads`): `.*` for a regular expression, `*?` for wildcards, nothing for plain text. While it is empty, it shows an example of what it takes.
- **The accent is pine**, mint on a dark page. It fills only small things (the Rename button, a choice in a list), in cream on pine or dark pine on mint. The checkboxes, the cursor and the focus ring take it too.
- **What is selected gets a tint, not a fill**, with the accent along its edge: the list's text and the marks of a change stay as they are on it.
- **A change in a name has four colours:** green (`--ok`) for what arrives, red (`--danger-bg`) for what goes, yellow (`--change`) for what is written another way, such as its case or the format of a date, and purple (`--move`) for what is put in another place. In the new name a mark is coloured text on its tint (`--ok-bg`, `--change-bg`, `--move-bg`); in the old name it is the tint under the list's own text. Yellow and purple show where the marks are made [by rule](../architecture.md#gui).
- A part of one mode (Recipe's chips and steps) stays in that mode's stylesheet, built from the tokens.
- **Plain values only**, the light page and then the dark one: no `light-dark()`, no `color-mix()`. The window is the system's web view, and that of macOS 13.0 (Safari 16.1) has neither.
- **Checked by** [`theme_test.go`](../../gui/theme_test.go) (contrast; a dark value for every colour; colours, fonts and corners in one file; parts defined once; nothing newer than the web view of macOS 13.0) and, in the app's own window, by `mise run test:window` for each mode.

## In the pages

- **The name in text** is `brr`, in lower case, bold and in `--brand`: `<b class="brr">brr</b>`, or `shell.branded(text)` in a script. Where colour is not possible (Markdown), bold alone. The window title and the menus are plain text: the system draws them.
- The logo in the pages is `/logo.svg`, the artwork itself. [How the icon files are built](tooling.md#icons).
