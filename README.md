# brr

Bulk renaming goes **brr** (Bulk Rename Repeat). A bulk file renamer for macOS, Windows and Linux: one engine, driven by a CLI, a config file or a GUI. [User guide](https://utluiz.github.io/brr/) · [plan and status](docs/plan.md) · [architecture](docs/architecture.md) · [actions](docs/reference/actions.md)

**Everything runs locally through `mise run <task>`.** No CI or cloud service is needed.

## Set up

Development is on macOS. Windows and Linux binaries are cross-built there. The dev loop, the tests and `package:local` also run on a Linux machine: [Linux](docs/reference/tooling.md#linux).

1. Install [mise](https://mise.jdx.dev/getting-started.html) and:
   - **macOS:** the Xcode Command Line Tools (`xcode-select --install`; the macOS app needs a C compiler).
   - **Linux:** GTK 4 and WebKitGTK 6.0 (`sudo apt install libgtk-4-1 libwebkitgtk-6.0-4` on Ubuntu). No C compiler is needed.
2. In the repo:

   ```sh
   mise trust
   mise install
   ```

`mise install` fetches Go and [resvg](https://github.com/linebender/resvg), which draws the icons. The Go dependencies are in the repository, in [`vendor/`](vendor/), so nothing else is downloaded: after that everything works offline.

## Dev loop

| Working on | Run | Loop |
|---|---|---|
| Engine, CLI | `mise run dev -- --add-prefix x -- file.txt` | Runs from source. Dry-run unless `--apply` |
| Pages (HTML, CSS, JS) | `mise run gui:browser`, then open http://127.0.0.1:5175 | No build step: edit, reload. Uses the real engine |
| App window, menus | `mise run gui`, or `mise run gui -- FOLDER` to open it there | Restart after a Go change. The CLI is built beside the app, so Command Line Tool… shows |

- Go changes under `gui/`, `panels/`, `platform/` or `core/` need the task restarted; page changes do not.
- Settings (`settings.json`), the rules last set (`rules.json`), saved recipes (`recipes/*.yaml`) and undo journals go to the per-user config folder: `~/Library/Application Support/brr` on macOS, `%AppData%\brr` on Windows, `~/.config/brr` on Linux. Set `BRR_STATE_DIR` to keep a dev run apart.
- **AI assist:** in the app, File → Create Rules with AI… (⌘K); it asks before downloading a model (0.4 or 1.1 GB, into `ai/` of the state folder), and deletes a downloaded one again on request. After that the CLI works too: `mise run dev -- suggest "remove the first 4 characters" --in FOLDER`. Set `BRR_AI_DIR` to keep the models elsewhere. The app can also ask Claude, OpenAI, Google AI Studio, Groq, OpenRouter or a server of the user's own, with the user's key: the dialog says what is sent, and where to, before a key is saved, and the key goes to the system's password store. [How it works](docs/architecture.md#ai-assist)
- **Pattern editor:** the button with three dots after a field for a regular expression. It tries the pattern on the names as it is typed and offers a built-in library of 491 patterns, three libraries on the internet that open in the browser, and a pattern written by the AI model of Create Rules with AI. The library is built from [`regexlib/sources/`](regexlib/sources) by `mise run regexes`. [How it works](docs/architecture.md#pattern-editor)
- **Languages:** the window speaks English, Spanish and Brazilian Portuguese (View → Language). Every text is a message with an id and an explanation, written in the code. Each language has one file, [`gui/locales/es.json`](gui/locales/es.json) and [`gui/locales/pt-BR.json`](gui/locales/pt-BR.json); [`gui/locales/en.reference.json`](gui/locales/en.reference.json) is the reference for translators (each id, its English words and what it is), written from the code by `mise run messages` and not loaded by the app. A text without a translation fails `go test ./gui/`. [How](docs/architecture.md#gui)
- Where things live: [repo layout](docs/reference/tooling.md#repo-layout-and-tests).

## Test

```sh
mise run test                          # engine, panels, app API, CLI, packaging tool
mise run test -- -run TestNumbering    # only the tests that match
mise run test:window                   # the hidden app window, used as a person would: clicks, keys, menus; pictures in dist/check/
mise run test:volumes                  # renames on disk images of APFS, HFS+, exFAT and FAT32 (macOS only, about a minute)
mise run check                         # formatting, vet and code analysis for macOS, Windows and Linux, no-GPL licence rule
mise run lint                          # the code analysis alone: golangci-lint, with the rules of .golangci.yml
mise run test:linux                    # the tests and the window check on Ubuntu, in Docker
mise run test:windows                  # builds the tests as .exe files in dist/windows-tests/
```

- Run `check` before sharing a change.
- **Linux:** `test:linux` builds the programs here and runs them in an Ubuntu container, so it needs Docker. They also run [on GitHub](#on-github) at every push. [Detail](docs/reference/tooling.md#linux)
- **Windows:** the tests and the window check run [on GitHub](#on-github) at every push. By hand: copy `dist/windows-tests/*.exe` to a Windows machine and run each one.
- **`test:window` opens no window** and stays in the background. Run it after changing pages or the shell: the window's web view is stricter than a browser (for example, it does not follow redirects), so a page can work in `gui:browser` and fail in the app. On macOS it also sends real clicks and keys and uses the real menus. **Add a step for every GUI change** in [check_native.go](cmd/brr-gui/check_native.go) instead of testing by hand.

## Build

```sh
mise run build
```

Fills `dist/`. The version comes from the [`VERSION`](VERSION) file.

| Folder | Contents |
|---|---|
| `macos-arm64/`, `macos-amd64/` | `brr` (CLI), `brr-gui` (app) |
| `windows-amd64/`, `windows-arm64/` | `brr.exe`, `brr-gui.exe` |
| `linux-amd64/`, `linux-arm64/` | `brr` (CLI), `brr-gui` (app) |
| `THIRD-PARTY-NOTICES.txt` | Licence texts of the dependencies; every download includes it |

The macOS programs need **macOS 13 or later**, the oldest that Go 1.27 runs on. The Linux app needs **GTK 4.8 and WebKitGTK 6.0 (2.40) or later**: Ubuntu 24.04, Debian 12, Fedora 38 and later. [Other distributions](docs/reference/tooling.md#linux)

**App icon:** the artwork is one file, [`assets/icon/icon.svg`](assets/icon/icon.svg). After changing it, run `mise run icons`: it rebuilds the icon files for macOS, Windows and Linux, which are kept in the repo. Sizes of 32 px and less are drawn from the simpler [`icon-small.svg`](assets/icon/icon-small.svg). [Detail](docs/reference/tooling.md#icons)

**Texts:** after adding or changing a text of the window, run `mise run messages` and give the text its words in each language's file in [`gui/locales/`](gui/locales/), under its id. A new language is one more file there and an entry in `gui.Languages`. [Detail](docs/architecture.md#gui)

**Dependencies:** the Go modules that brr is built from are kept in [`vendor/`](vendor/). After adding, removing or updating one, run `mise run vendor` and commit the folder with `go.mod` and `go.sum`. [Detail](docs/reference/tooling.md#local-first)

## Distribute

Direct download, no app store. Follow the steps below by hand, or run them [on GitHub](#on-github).

1. Set the new number in `VERSION`: `mise run version patch` (or `minor`, `major`) counts up, and `mise run version 1.2.0-rc.1` sets that number, a release candidate.
2. Build everything, try the built app in the web view, and make the downloads:

   ```sh
   mise run package
   ```

3. Upload the contents of `dist/release/` to the download host.

| In `dist/release/` | For |
|---|---|
| `brr-<version>-macos.dmg` | The app, for Intel and Apple Silicon Macs, with the CLI inside. Drag it into Applications |
| `brr-<version>-windows-x64.zip`, `…-arm64.zip` | The app, `brr.exe`, with the CLI in `bin\`. No installer |
| `brr_<version>_amd64.deb`, `…_arm64.deb` | The app and the CLI, for Ubuntu and Debian: `sudo apt install ./brr_….deb` |
| `brr-<version>-linux-x64.tar.gz`, `…-arm64.tar.gz` | The app and the CLI, for other distributions. `README.txt` inside says what to install |
| `brr-cli-<version>-macos.zip`, `…-windows-x64.zip`, `…-windows-arm64.zip`, `…-linux-x64.tar.gz`, `…-linux-arm64.tar.gz` | The CLI |
| `SHA256SUMS` | Check a download with `shasum -a 256 -c SHA256SUMS` |

`dist/macos-universal/brr.app` is the same app, unpacked, to try locally.

**The CLI in a terminal:** the `.deb` installs `brr` in `/usr/bin`. Elsewhere the app's menu has **Command Line Tool…**, which puts `brr` on the path when asked and shows the command that does the same by hand. [How](docs/reference/tooling.md#the-cli-on-the-path)

**Opening on a folder:** `brr gui [FOLDER]` opens the app's window there, as `open .` opens Finder; the file manager's right-click menu has **Rename with brr**, in the system's language. macOS reads the entry from the app (Finder → Services), the `.deb` installs it for Files, and on Windows File → Show in Explorer's Right-Click Menu adds it. [Detail](docs/architecture.md#from-outside-the-window)

**Faster, without the tests:**

```sh
mise run package:local      # seconds: this machine only → dist/local/brr.app and dist/local/brr (CLI); on Linux, the .deb and the archives
mise run package:untested   # every download, as package makes them, without trying the built app first
```

- `package:local` builds for this machine's processor alone and leaves `dist/release/` as it is. Open the result with `open dist/local/brr.app`.
- `build` and `package` run on a Mac: the macOS app is signed and its disk image built with macOS tools.
- Neither runs a test. Before a release, use `mise run package`: it tries the built app in the web view and stops if the window does not work.

**Before a public release:**

- **The downloads are not signed with a certificate,** so macOS and Windows warn the user on first launch: [signing](docs/reference/tooling.md#signing).

Not built: a Windows installer, signing and notarisation (`mise run sign`), and rpm, Flatpak or AppImage packages. [Detail](docs/reference/tooling.md#packaging)

## User guide

For whoever uses brr: the [website](https://utluiz.github.io/brr/) and the [wiki](https://github.com/utluiz/brr/wiki). The pages are written once, in [`wiki/`](wiki/), as the wiki reads them, and the website ([Docusaurus](https://docusaurus.io), in [`website/`](website/)) is built from the same files.

```sh
mise run docs:dev      # the website at http://localhost:3000/brr/; an edit in wiki/ shows at once
mise run docs          # builds it into website/build/; a link, an anchor or a picture that leads nowhere fails it
mise run docs:shots    # takes the pictures again from the app, into wiki/images/ (macOS; no window opens)
```

- **A new page** is a file in `wiki/` and a line in [`_Sidebar.md`](wiki/_Sidebar.md). A link to another page is its file name: `[Tokens](Tokens)`.
- **A new picture** is an entry in [`website/shots/tour.js`](website/shots/tour.js).
- **These tasks download:** Node and the website's packages, when one of them first runs.
- **Published with a release,** [on GitHub](#on-github). [Detail](docs/reference/tooling.md#user-guide)

## On GitHub

The workflows in [`.github/workflows/`](.github/workflows/) call the same tasks. The repo is public, so GitHub's runners are free.

| When | What runs |
|---|---|
| Push to the main branch, pull request | Every test: `check` and `test` on macOS, Windows and Linux; `test:window` and `test:volumes` on macOS 15 (Intel) and 26; `test:window` on Windows, and the Windows tests on a network share; on Ubuntu 24.04 and 26.04 the `.deb`, installed, and `test:window`. A **snapshot**: the downloads of that commit, kept 14 days (Actions → the run → Artifacts) |
| By hand: Actions → **test** → Run workflow | Every test, on the chosen branch |
| By hand: Actions → **release** → Run workflow | Every test, then the number in `VERSION` goes up (patch, minor or major, as chosen) or is set to the number typed, `package`, a commit and tag `v1.2.3`, and a GitHub release with the downloads. Then the [user guide](#user-guide) of the release goes to the website and the wiki |

- **A test command that fails runs again on GitHub,** up to three times in all, and a run that passed only then carries a warning: [`tools/retry`](tools/retry/main.go). On a developer's machine it runs once; `BRR_TEST_ATTEMPTS=3 mise run test` does the same there.
- **A window check that fails leaves its evidence:** Actions → the run → Artifacts → `window-check-<system>` holds the pictures of the steps and, for a step that failed, a picture of the window and the state of the page; on Windows, the state of the page alone ([dev loop](docs/reference/tooling.md#dev-loop)).
- **A release publishes nothing if a step fails.** It runs on the main branch only; the "keep" option releases the number in `VERSION` unchanged.
- **Release candidates:** a number typed in the form's version field takes the place of the choice, and one such as `1.2.0-rc.1` is a candidate, which GitHub shows as a pre-release. From a candidate, "patch" gives its release, `1.2.0`.
- **The guide follows a release, not a candidate.** Set up once: Settings → Pages → Source: **GitHub Actions**; Settings → General → Features → **Wikis**; and the first page of the wiki, made by hand, which the release replaces. Where the guide of a release was not published, **Re-run failed jobs** on the run of that release publishes it. A push builds the website with the tests and publishes nothing.
- **Release notes:** the text of the form's notes field, then the commits made on the main branch since the last release, then GitHub's list of merged pull requests and contributors. For a release, the last release is the one before its candidates.

## More

- [Decisions](docs/decisions.md) · [rename safety and network folders](docs/reference/safety.md) · [edge cases and known limits](docs/reference/audit.md) · [tooling and distribution](docs/reference/tooling.md)
- Licence: [MIT](LICENSE)
