// The part of the window every mode shares: the calls to the engine, the
// mode switcher, the import/export dialog, the About screen, and the layout
// that is kept between runs. A mode is a page under /modes/<id>/ that loads this file;
// the chain lives in the Go shell, so moving between modes keeps every rule.

const shell = (() => {
  const MAC = /Mac|iPhone|iPad/.test(navigator.platform);
  const WIN = /Win/.test(navigator.platform);

  // ?scheme=light or ?scheme=dark shows the page in that scheme, whatever the
  // system's is. docs/design/ uses it to show both side by side. The colours
  // follow the system's scheme, so the rules for a dark system are told to
  // hold always, or never.
  const scheme = new URLSearchParams(location.search).get("scheme");
  if (scheme === "light" || scheme === "dark") {
    document.documentElement.style.colorScheme = scheme;
    const dark = "(prefers-color-scheme: dark)";
    for (const sheet of document.styleSheets) {
      for (const rule of sheet.cssRules) {
        if (rule.media?.mediaText.includes(dark)) rule.media.mediaText = scheme === "dark" ? rule.media.mediaText.replace(dark, "(min-width: 0px)") : "not all";
      }
    }
  }

  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  };

  /**
   * Puts a list that floats over the page at a place from the left, and
   * keeps it inside the window, 8 pixels from an edge: it moves left by what
   * would be out of sight. The script works that out from the list's width
   * as it reads it now, and the web view once more as it draws the list. A
   * list can be wider when it is drawn: where the system draws scroll bars
   * beside the text, a list that scrolls gains one, and a web view may count
   * it only after the script has read.
   */
  function keepInside(list, left) {
    left = Math.max(8, Math.min(left, innerWidth - list.offsetWidth - 8));
    list.style.left = `${left}px`;
    list.style.transform = `translateX(max(${8 - left}px, min(0px, calc(100vw - ${left + 8}px - 100%))))`;
  }

  /**
   * Calls the engine. Resolves to the reply; a refusal carries .error or
   * .problems. A call that makes the list or changes the files shows the
   * loader while its answer is long in coming: see waiting.
   */
  async function api(path, body, more = {}) {
    const answered = waiting(path);
    try {
      const response = await fetch(`/api/${path}`, body === undefined ? {} : {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        ...more,
      });
      const reply = await response.json();
      if (!response.ok) reply.failed = true;
      return reply;
    } finally {
      answered();
    }
  }

  // ------------------------------------------------------------------ layout --
  // How the window was left: the tree, the switches of the view. The session
  // writes it to its settings, so the next run starts the same way. See
  // Layout in gui/app.go.

  let layout = { tree: { open: [] } };
  let unsaved;

  /** Takes the layout the session kept. */
  function restore(kept) {
    if (kept) layout = kept;
    // A page that is left takes its last changes with it.
    addEventListener("pagehide", () => { if (unsaved) saveLayout({ keepalive: true }); });
    return layout;
  }

  function saveLayout(more) {
    clearTimeout(unsaved);
    unsaved = null;
    return api("layout", layout, more).catch(() => {});
  }

  /** Changes part of the layout. It is saved a moment later, so a burst of changes is one save. */
  function keep(change) {
    Object.assign(layout, change);
    clearTimeout(unsaved);
    unsaved = setTimeout(saveLayout, 200);
  }

  // ---------------------------------------------------------------- language --
  // The words are English in the pages and in the scripts. Each text is a
  // message, written where it is used: its id, its English words, and what
  // it is, for whoever translates it.
  //
  //   t({ id: "window.rename", defaultMessage: "Rename", description: "The main button; it renames the selected items" })
  //   <button data-i18n="window.rename: The main button; it renames the selected items">Rename</button>
  //
  // /locale.js, which a page loads before this file, brings the language the
  // app speaks and its words for each id: see gui/locale.go. A message the
  // catalogue lacks stays English and its id is noted in `untranslated`,
  // which the checks read. Nothing is looked up by its English words.

  const locale = window.brrLocale || { lang: "en", messages: {} };
  const lang = locale.lang;
  const words = locale.messages || {};
  const untranslated = new Set();
  document.documentElement.lang = lang;

  // Whether a text has words of its own: "{name}: {reason}" has none.
  const worded = (text) => /\p{L}/u.test(text.replace(/\{\w+\}/g, ""));

  /** The words of a message in the app's language. {name} in them stands for values.name. */
  function t(message, values) {
    let out = words[message.id];
    if (!out) {
      if (lang !== "en" && worded(message.defaultMessage)) untranslated.add(message.id);
      out = message.defaultMessage;
    }
    return values ? out.replace(/\{(\w+)\}/g, (all, name) => (name in values ? values[name] : all)) : out;
  }

  /** A message that counts: `one` for 1, `many` for the rest. {n} in them is the count. */
  const plural = (n, one, many, values) => t(n === 1 ? one : many, { n, ...values });

  // Button labels are written in title case, the convention of macOS and Linux; Windows uses sentence case.
  // A catalogue writes them the way its language does, on both.
  // (No lookbehind in the pattern: the web view of macOS 13.0 to 13.2 cannot read one, and the whole file would fail.)
  const cased = (s) => (!WIN || lang !== "en" ? s : s.replace(/(\s)([A-Z])(?=[a-z])/g, (all, space, c) => space + c.toLowerCase()));
  const label = (message, values) => cased(t(message, values));

  /**
   * Puts the text a page's file was written with in the app's language,
   * under `root`. An element names the message its text is with data-i18n,
   * and the one of its title, placeholder, aria-label or alt with
   * data-i18n-title and so on: the id, a colon, and what the text is.
   *
   *   <label data-i18n="classic.case.except: Label of the field for words that keep their case"
   *          data-i18n-title="classic.case.except.tip: Tooltip of that field" title="Words to leave…">Except</label>
   *
   * The text is the element's own: what its elements hold has names of its
   * own. A script puts its own texts through t, and what the folder holds
   * (names, paths) is never looked up.
   */
  function localize(root = document.body) {
    if (lang === "en") return root;
    const put = (text, out) => text.replace(/^(\s*)[\s\S]*?(\s*)$/, (all, before, after) => before + out + after);
    // The words of the message an attribute names: "id: what it is".
    const named = (element, attribute) => {
      const id = element.getAttribute(attribute).split(":", 1)[0].trim();
      if (!words[id]) untranslated.add(id);
      return words[id];
    };
    const marked = (attribute) =>
      [root, ...root.querySelectorAll(`[${attribute}]`)].filter((element) => element.hasAttribute(attribute) && !element.closest('[translate="no"]'));
    for (const element of marked("data-i18n")) {
      // An option without a value sends its text: that stays what it was.
      if (element.tagName === "OPTION" && !element.hasAttribute("value")) element.setAttribute("value", element.value);
      const out = named(element, "data-i18n");
      const text = [...element.childNodes].find((node) => node.nodeType === Node.TEXT_NODE && /\p{L}/u.test(node.nodeValue));
      if (out && text) text.nodeValue = put(text.nodeValue, out);
    }
    for (const name of ["title", "placeholder", "aria-label", "alt"]) {
      for (const element of marked("data-i18n-" + name)) {
        const out = named(element, "data-i18n-" + name);
        if (out) element.setAttribute(name, out);
      }
    }
    return root;
  }
  localize();

  // ------------------------------------------------------------------ loader --
  // What takes a while shows the app's mark at work: the b in the middle and
  // round it the files with their r, each one bright in its turn, so the ring
  // turns the way it seems to in the icon (logo.svg). Under the mark the
  // session says what it is busy with, and Stop ends what can be ended: see
  // gui/working.go.
  //
  // The loader is for the calls that make the list or change the files. It
  // waits a moment before it shows: an answer that comes at once shows nothing.

  const SLOW = new Set(["state", "open", "panels", "chain", "preview", "select", "glimpse", "rename", "undo", "import", "reset"]);
  const BUSY_AFTER = 400; // milliseconds without an answer before the loader shows
  const BUSY_ASKS = 250;  // and between two questions about how far the session is
  const FILE = `<path class="paper" d="M457 52H539L585 98V222a18 18 0 0 1 -18 18H457a18 18 0 0 1 -18 -18V70a18 18 0 0 1 18 -18Z"/>
    <path class="fold" d="M539 52V87.2a10.8 10.8 0 0 0 10.8 10.8H585Z"/>
    <path class="r" d="M488.2 119.3V195.3M488.2 146.3A27 27 0 0 1 535.8 128.9"/>`;
  const MARK = `<svg viewBox="0 0 1024 1024" aria-hidden="true"><rect class="ground" width="1024" height="1024" rx="230"/>
    ${[0, 1, 2, 3, 4, 5, 6, 7].map((n) => `<g class="file" style="--n: ${n}" transform="rotate(${45 * n} 512 512)">${FILE}</g>`).join("")}
    <g class="b"><path d="M416 354V670"/><circle cx="512" cy="574" r="96"/></g></svg>`;

  /** The mark at work, to put beside what waits: see .busy-mark in shell.css. */
  function busyMark() {
    const mark = el("span", "busy-mark");
    mark.innerHTML = MARK;
    return mark;
  }

  let loader;         // the loader, once it was needed
  let unanswered = 0; // the slow calls that wait for their answer
  let busyShows;      // the timer that shows the loader
  let busyAsks;       // the timer of its next question

  /** Notes a call that waits for its answer. What it returns is called once the answer is there. */
  function waiting(path) {
    if (!SLOW.has(path)) return () => {};
    if (++unanswered === 1) busyShows = setTimeout(showBusy, BUSY_AFTER);
    return () => {
      if (--unanswered > 0) return;
      clearTimeout(busyShows);
      clearTimeout(busyAsks);
      if (loader) loader.hidden = true;
    };
  }

  function showBusy() {
    if (!loader) {
      loader = el("div", "busy");
      loader.id = "busy";
      loader.innerHTML = `<div class="busy-card" role="progressbar" aria-valuemin="0"><span id="busy-says"></span>
        <button id="busy-stop" hidden>${t({ id: "shell.busy.stop", defaultMessage: "Stop", description: "Button of the loader that shows over the window while files are read; ends the reading before it is done." })}</button></div>`;
      loader.firstChild.prepend(busyMark());
      loader.querySelector("#busy-stop").onclick = () => fetch("/api/working/stop", { method: "POST" }).catch(() => {});
    }
    // A dialog in front covers the page: the loader then shows inside it.
    (document.querySelector("dialog[open]") || document.body).append(loader);
    busySays({});
    loader.hidden = false;
    const ask = async () => {
      const now = await fetch("/api/working").then((response) => response.json()).catch(() => null);
      if (!unanswered) return;
      if (now) busySays(now);
      busyAsks = setTimeout(ask, BUSY_ASKS);
    };
    ask();
  }

  /** Puts what the session is busy with under the mark: see Working in gui/working.go. */
  function busySays(now) {
    const text = {
      "pages": () => t({ id: "shell.busy.pages", defaultMessage: "Reading page numbers: {done} of {total}", description: "Shown under the loader while the pictures of scanned pages are read for the page number printed on each; {done} is how many are read, {total} how many there are." }, now),
      "pages.again": () => t({ id: "shell.busy.pages.again", defaultMessage: "Reading unclear pages again, more carefully: {done} of {total}", description: "Shown under the loader while the scanned pages whose number was not clear are read a second time, by a slower and better reading; {done} is how many are read, {total} how many there are." }, now),
      "rename": () => (now.total
        ? t({ id: "shell.busy.rename.count", defaultMessage: "Renaming: {done} of {total}", description: "Shown under the loader while the files are renamed; {done} is how many are renamed, {total} how many there are." }, now)
        : t({ id: "shell.busy.rename", defaultMessage: "Renaming…", description: "Shown under the loader while the files are renamed, before the first one is done." })),
      "undo": () => t({ id: "shell.busy.undo", defaultMessage: "Putting the names back…", description: "Shown under the loader while Undo Rename gives the files their earlier names back." }),
    }[now.what] || (() => t({ id: "shell.busy.working", defaultMessage: "Working…", description: "Shown under the loader while the window waits for the app and there is nothing more to say." }));
    const card = loader.firstChild;
    const says = loader.querySelector("#busy-says");
    if (says.textContent !== text()) says.textContent = text();
    card.setAttribute("aria-label", says.textContent);
    if (now.total) {
      card.setAttribute("aria-valuemax", now.total);
      card.setAttribute("aria-valuenow", now.done);
    } else {
      card.removeAttribute("aria-valuemax");
      card.removeAttribute("aria-valuenow");
    }
    loader.querySelector("#busy-stop").hidden = !(now.what && now.can_stop);
  }

  /**
   * Fills the mode switcher, in the order of the modes' keys. Choosing a
   * mode saves it and loads its page; so does its key with ⌘ (Ctrl on
   * Windows): ⌘1, ⌘2, ⌘3, as the View menu shows them.
   */
  function modeSwitcher(select, state) {
    const modes = [...state.modes].sort((a, b) => (a.key || "").localeCompare(b.key || ""));
    const go = async (id) => {
      if (unsaved) await saveLayout();
      await api("mode", { id });
      location.href = `/modes/${id}/`;
    };
    select.replaceChildren(...modes.map((m) => {
      const option = el("option", "", m.title);
      option.value = m.id;
      option.title = m.description;
      return option;
    }));
    select.value = state.mode;
    select.addEventListener("change", () => go(select.value));
    document.addEventListener("keydown", (e) => {
      if (!(MAC ? e.metaKey : e.ctrlKey) || e.altKey || e.shiftKey) return;
      const mode = modes.find((m) => m.key && m.key === e.key);
      if (!mode) return;
      e.preventDefault();
      if (mode.id !== state.mode) go(mode.id);
    });
    // View → Mode of the menu bar asks the page, so that it goes the same way:
    // what is not saved yet is saved first. A page that the shell takes away
    // does not get its last changes out of every web view.
    import("/wails/runtime.js")
      .then((wails) => modes.forEach((mode) => wails.Events.On("mode-" + mode.id, () => {
        if (mode.id !== state.mode) go(mode.id);
      })))
      .catch(() => {});
  }

  /**
   * The import/export dialog: the rules as a command or a config file, to
   * copy out, or to paste in. onImport gets the new state.
   */
  let dialog;
  async function transfer(onImport) {
    if (!dialog) {
      dialog = el("dialog", "transfer");
      dialog.innerHTML = `
        <h2>${t({ id: "shell.transfer.title", defaultMessage: "Rules as text", description: "Title of the import/export dialog, and the name of its text box for screen readers." })}</h2>
        <p>${t({ id: "shell.transfer.intro", defaultMessage: "Copy the rules to use them in a terminal or a config file, or paste rules here and import them.", description: "Introduction under the title of the import/export dialog; says what the dialog is for." })}</p>
        <div class="line">
          <label for="transfer-as">${t({ id: "shell.transfer.as", defaultMessage: "Show as", description: "Label of the dropdown of the import/export dialog that chooses the notation, as in “Show as: Config file (YAML)”." })}</label>
          <select id="transfer-as">
            <option value="sh">${t({ id: "shell.transfer.as.sh", defaultMessage: "Command (macOS, Linux)", description: "Choice of “Show as” in the import/export dialog: the rules as a command for a terminal of macOS or Linux." })}</option>
            <option value="powershell">${t({ id: "shell.transfer.as.powershell", defaultMessage: "Command (PowerShell)", description: "Choice of “Show as” in the import/export dialog: the rules as a command for PowerShell, the terminal of Windows." })}</option>
            <option value="yaml">${t({ id: "shell.transfer.as.yaml", defaultMessage: "Config file (YAML)", description: "Choice of “Show as” in the import/export dialog: the rules as a config file in YAML notation." })}</option>
            <option value="json">${t({ id: "shell.transfer.as.json", defaultMessage: "Config file (JSON)", description: "Choice of “Show as” in the import/export dialog: the rules as a config file in JSON notation." })}</option>
          </select>
          <span class="spacer"></span>
          <button id="transfer-copy">${t({ id: "shell.dialog.copy", defaultMessage: "Copy", description: "Button of the import/export dialog and of the AI dialog; copies the rules shown in the text box to the clipboard." })}</button>
        </div>
        <textarea id="transfer-text" spellcheck="false" aria-label="${t({ id: "shell.transfer.title", defaultMessage: "Rules as text", description: "Title of the import/export dialog, and the name of its text box for screen readers." })}"></textarea>
        <p id="transfer-problems" role="alert"></p>
        <div class="line">
          <span class="spacer"></span>
          <button id="transfer-close">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
          <button id="transfer-import" class="primary">${t({ id: "shell.transfer.import", defaultMessage: "Import", description: "Main button of the import/export dialog; makes the rules in the text box the rules of the window (verb)." })}</button>
        </div>`;
      document.body.append(dialog);
    }
    const $ = (id) => dialog.querySelector(`#${id}`);
    const texts = await api("export");
    const as = $("transfer-as");
    as.value = layout.transfer_as || (WIN ? "powershell" : "sh");
    // Rules that a command cannot say are written as no command: texts.problem says why.
    const show = () => { $("transfer-text").value = texts[as.value]; $("transfer-problems").textContent = texts[as.value] ? "" : texts.problem || ""; };
    as.onchange = () => { keep({ transfer_as: as.value }); show(); };
    $("transfer-copy").onclick = () => {
      // The clipboard API exists only where the page counts as secure, which
      // a web view may not grant; copying the selection works everywhere.
      const text = $("transfer-text");
      const fallback = () => { text.select(); document.execCommand("copy"); };
      text.select();
      if (navigator.clipboard) navigator.clipboard.writeText(text.value).catch(fallback);
      else fallback();
    };
    $("transfer-close").onclick = () => dialog.close();
    $("transfer-import").onclick = async () => {
      const reply = await api("import", { text: $("transfer-text").value });
      if (reply.failed) {
        $("transfer-problems").textContent = (reply.problems || [{ message: reply.error }]).map((p) => p.message).join(" ");
        return;
      }
      dialog.close();
      onImport(reply);
    };
    show();
    dialog.showModal();
  }

  /** The text field that has the keyboard, if one does. */
  const typingIn = () => {
    const field = document.activeElement;
    return field?.matches?.('textarea, input:not([type]), input[type="text"], input[type="search"], input[type="number"]') ? field : null;
  };

  /** Native menu → page. The runtime is simply missing in a plain browser. */
  function onMenu(handlers) {
    import("/wails/runtime.js")
      // A dialog is in front: the menu bar does nothing to the page behind it.
      .then((wails) => Object.entries(handlers).forEach(([name, fn]) => wails.Events.On(name, () => {
        if (!document.querySelector("dialog[open]")) fn();
      })))
      .catch(() => {});
  }

  /**
   * Undo, Redo and Select All of the Edit menu belong to the text field that
   * has the keyboard, in a dialog too. With none, they are the page's: it
   * says what they do to the rest with onEdit.
   */
  const fieldEdits = {
    undo: () => document.execCommand("undo"),
    redo: () => document.execCommand("redo"),
    "select-all": (field) => field.select(),
  };
  let pageEdits = {};
  const onEdit = (handlers) => { pageEdits = handlers; };
  import("/wails/runtime.js")
    .then((wails) => Object.entries(fieldEdits).forEach(([name, edit]) => wails.Events.On("edit-" + name, () => {
      const field = typingIn();
      if (field) edit(field);
      else if (!document.querySelector("dialog[open]")) pageEdits[name]?.();
    })))
    .catch(() => {});

  // View → Theme. theme.css is served for the theme that is kept, so the
  // page reads it again; the colours on show stay until the new ones are there.
  import("/wails/runtime.js")
    .then((wails) => wails.Events.On("theme", () => {
      const sheets = () => [...document.querySelectorAll('link[rel="stylesheet"][href^="/theme.css"]')];
      const last = sheets().pop();
      if (!last) return;
      const next = last.cloneNode();
      next.href = `/theme.css?${Date.now()}`;
      // The newest sheet is the last one. Once it is there, every older one goes, also one
      // that is still on its way: two changes in a row end with the colours of the second.
      next.onload = () => { for (const old of sheets()) { if (old === next) break; old.remove(); } };
      last.after(next);
    }))
    .catch(() => {});

  // View → Language. Every text of the page is in the old language: the
  // page loads again, with the rules and the list as the session holds them.
  import("/wails/runtime.js")
    .then((wails) => wails.Events.On("language", () => location.reload()))
    .catch(() => {});

  /** Text with every "brr" in it set in the brand's colour: see .brr in shell.css. */
  function branded(text, name = "brr") {
    const parts = document.createDocumentFragment();
    text.split(name).forEach((part, i) => {
      if (i) parts.append(el("b", "brr", name));
      parts.append(part);
    });
    return parts;
  }

  /**
   * The About screen: the logo, what the app is, its version and when it
   * was built, in UTC as the build wrote it (2026-12-28T14:03:07Z). The About
   * entry of the menu opens it, in every mode.
   */
  let aboutDialog;
  async function about() {
    const info = await api("about");
    if (!aboutDialog) {
      aboutDialog = el("dialog", "about");
      aboutDialog.setAttribute("aria-labelledby", "about-title");
      aboutDialog.innerHTML = `
        <img id="about-logo" src="/logo.svg" alt="">
        <h2 id="about-title"></h2>
        <p id="about-stands-for"></p>
        <p id="about-build"></p>
        <button id="about-close" class="primary">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>`;
      document.body.append(aboutDialog);
      aboutDialog.querySelector("#about-close").onclick = () => aboutDialog.close();
    }
    const $ = (id) => aboutDialog.querySelector(`#${id}`);
    $("about-title").replaceChildren(branded(info.tagline, info.name));
    // "Bulk Rename Repeat": the first letters are the name.
    $("about-stands-for").replaceChildren(...info.stands_for.split(" ").flatMap((word, i) =>
      [i ? " " : "", el("b", "brr", word[0]), word.slice(1)]));
    $("about-build").textContent = info.built
      ? t({ id: "shell.about.version.built", defaultMessage: "Version {version} · built {built}", description: "Line of the About dialog; {version} is the app's version number, {built} the date and time of the build, in ISO digits." }, info)
      : t({ id: "shell.about.version", defaultMessage: "Version {version}", description: "Line of the About dialog when the moment of the build is not known; {version} is the app's version number." }, info);
    if (!aboutDialog.open) aboutDialog.showModal();
  }

  /**
   * Check for Updates…: says whether a version later than this one has been
   * released, and opens the page of that release, where it is downloaded.
   * The session asks GitHub, and only now: see gui/update.go. The entry of
   * the menu is next to About, in every mode.
   */
  let updatesDialog;
  let updatesAsked = 0; // the answer to an earlier question says nothing any more
  async function updates() {
    if (!updatesDialog) {
      updatesDialog = el("dialog", "updates");
      updatesDialog.setAttribute("aria-labelledby", "updates-title");
      updatesDialog.innerHTML = `
        <div role="status">
          <h2 id="updates-title"></h2>
          <p id="updates-says"></p>
        </div>
        <div class="line">
          <span class="spacer"></span>
          <button id="updates-close">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
          <button id="updates-open" class="primary" hidden>${label({ id: "shell.updates.open", defaultMessage: "Open Release Page", description: "Button of the update dialog; opens the web page of the latest release in the browser, where the new version is downloaded." })}</button>
        </div>`;
      document.body.append(updatesDialog);
    }
    const $ = (id) => updatesDialog.querySelector(`#${id}`);
    const show = (title, says, more = {}) => {
      $("updates-title").replaceChildren(branded(title));
      $("updates-says").replaceChildren(branded(says));
      $("updates-says").classList.toggle("bad", !!more.bad);
      $("updates-open").hidden = !more.open;
    };
    $("updates-close").onclick = () => updatesDialog.close();
    $("updates-open").onclick = async () => {
      const reply = await api("update/open", {}).catch(() => ({ failed: true }));
      if (reply.failed) show($("updates-title").textContent, reply.error || "", { bad: true, open: true });
    };

    const asked = ++updatesAsked;
    show(t({ id: "shell.updates.checking", defaultMessage: "Checking for updates…", description: "Heading of the update dialog, which Check for Updates… of the menu opens, while the app asks GitHub whether a later version has been released." }), "");
    if (!updatesDialog.open) updatesDialog.showModal();
    const reply = await api("update").catch(() => ({ failed: true }));
    if (asked !== updatesAsked || !updatesDialog.open) return;
    if (reply.failed) {
      // The page of the release is still worth a look: the reason may be GitHub's limit on questions.
      show(t({ id: "shell.updates.failed", defaultMessage: "Updates could not be checked", description: "Heading of the update dialog when GitHub did not say which version is the latest; the reason follows under it." }),
        reply.error || "", { bad: true, open: reply.opens });
    } else if (reply.newer) {
      show(t({ id: "shell.updates.newer", defaultMessage: "A newer version is available", description: "Heading of the update dialog when a version later than the one that runs has been released." }),
        t({ id: "shell.updates.newer.says", defaultMessage: "brr {latest} can be downloaded from its release page. This is version {current}.", description: "Sentences under the heading of the update dialog when a later version has been released; brr is the app's name, {latest} the number of the latest version, {current} that of the one that runs." }, reply),
        { open: reply.opens });
      $("updates-open").focus();
    } else {
      show(t({ id: "shell.updates.latest", defaultMessage: "brr is up to date", description: "Heading of the update dialog when no version later than the one that runs has been released; brr is the app's name." }),
        t({ id: "shell.updates.latest.says", defaultMessage: "This is version {current}. No later version has been released.", description: "Sentences under the heading of the update dialog when the app is up to date; {current} is the number of the version that runs." }, reply));
    }
  }
  /**
   * Command Line Tool…: has a terminal find brr, the tool that came with the
   * app, and takes that back. The dialog says how the tool stands, what
   * Install would do, and the command that does the same by hand. Nothing
   * happens before Install is chosen. The session does it, each system in
   * its own way: see gui/cli.go. The entry of the menu is near About, in
   * every mode, when the app has a tool with it.
   */
  let cliDialog;
  async function cli() {
    if (!cliDialog) {
      cliDialog = el("dialog", "cli");
      cliDialog.setAttribute("aria-labelledby", "cli-title");
      cliDialog.innerHTML = `
        <div role="status">
          <h2 id="cli-title"></h2>
          <p id="cli-says"></p>
        </div>
        <div id="cli-more"></div>
        <p id="cli-problem" class="bad" role="alert"></p>
        <div class="line">
          <button id="cli-remove" hidden>${label({ id: "shell.cli.remove", defaultMessage: "Remove", description: "Button of the command line tool dialog, shown once a terminal finds the tool; takes away the link, or the folder from the Path variable, that Install made." })}</button>
          <span class="spacer"></span>
          <button id="cli-close">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
          <button id="cli-install" class="primary" hidden>${label({ id: "shell.cli.install", defaultMessage: "Install", description: "Main button of the command line tool dialog; has a terminal find brr, the app's program for the terminal, as the sentence above it says." })}</button>
        </div>`;
      document.body.append(cliDialog);
    }
    const $ = (id) => cliDialog.querySelector(`#${id}`);
    // The words of a message, with its values set apart as what they are: paths.
    const told = (message, values = {}) => {
      const parts = document.createDocumentFragment();
      for (const part of t(message).split(/(\{\w+\})/)) {
        const name = part.slice(1, -1);
        if (!/^\{\w+\}$/.test(part) || !(name in values)) { parts.append(branded(part)); continue; }
        const path = el("code", "", values[name]);
        path.setAttribute("translate", "no");
        parts.append(path);
      }
      return parts;
    };
    // A sentence over a line to copy: a command, a folder.
    const toCopy = (message, text, values) => {
      const part = el("div", "hand"), says = el("p"), line = el("div", "line"), code = el("code", "", text);
      const copy = el("button", "", label({ id: "shell.cli.copy", defaultMessage: "Copy", description: "Button of the command line tool dialog, beside a command, a folder or a line of a file; copies that text to the clipboard." }));
      says.append(told(message, values));
      code.setAttribute("translate", "no");
      copy.onclick = () => {
        // As the rules-as-text dialog copies: the clipboard API where the
        // page counts as secure, the selection elsewhere.
        const fallback = () => { getSelection().selectAllChildren(code); document.execCommand("copy"); };
        if (navigator.clipboard) navigator.clipboard.writeText(text).catch(fallback);
        else fallback();
      };
      line.append(code, copy);
      part.append(says, line);
      return part;
    };
    // The button the keyboard is on: Install where it is offered.
    const main = () => ($("cli-install").hidden ? $("cli-close") : $("cli-install"));
    const show = (tool, problem = "") => {
      // Install is offered where it would change something, and nothing is in its way.
      const offer = tool.state === "absent" || tool.state === "elsewhere";
      const path = tool.how === "path";
      let title = t({ id: "shell.cli.offer", defaultMessage: "Use brr in a terminal", description: "Heading of the command line tool dialog, which Command Line Tool… of the menu opens, while a terminal does not find the tool; brr is the name of the app and of its program for the terminal." });
      let says;
      if (tool.state === "ready") {
        title = t({ id: "shell.cli.ready", defaultMessage: "brr is ready in a terminal", description: "Heading of the command line tool dialog when a terminal finds the tool; brr is the name of the app and of its program for the terminal." });
        says = tool.fixed
          ? { id: "shell.cli.ready.fixed", defaultMessage: "Type brr in a terminal window. The tool is at {tool}, where it was installed with the app.", description: "Sentences under the heading of the command line tool dialog when the tool was installed by the app's package and nothing is left to do; brr is what is typed, {tool} the full path of the tool." }
          : path
            ? { id: "shell.cli.ready.path", defaultMessage: "Type brr in a new terminal window. The tool's folder, {place}, is in the Path variable of your account.", description: "Sentences under the heading of the command line tool dialog on Windows once Install has worked; brr is what is typed, {place} the folder of the tool, Path the name of the variable of Windows." }
            : { id: "shell.cli.ready.link", defaultMessage: "Type brr in a new terminal window. The link at {place} leads to the tool that came with this app.", description: "Sentences under the heading of the command line tool dialog on a Mac and on Linux once Install has worked; brr is what is typed, {place} the full path of the link." };
      } else if (tool.state === "elsewhere") {
        says = { id: "shell.cli.elsewhere", defaultMessage: "The link at {place} leads to another copy of the tool, {other}. Install points it at the one that came with this app.", description: "Sentences under the heading of the command line tool dialog when a link already answers to brr and leads to the tool of another copy of the app; {place} is the full path of the link, {other} where it leads; Install is the dialog's button." };
      } else if (tool.state === "taken") {
        title = t({ id: "shell.cli.taken", defaultMessage: "Another brr is in the way", description: "Heading of the command line tool dialog when a file of another program already has the name brr where the link would go." });
        says = { id: "shell.cli.taken.says", defaultMessage: "{other} is not a link that brr made, so it is left as it is. To use the tool that came with this app, move that file away and choose Command Line Tool… again.", description: "Sentences under the heading of the command line tool dialog when a file of another program has the tool's name; {other} is the full path of that file, brr the app's name, Command Line Tool… the entry of the menu." };
      } else if (tool.state === "adrift") {
        title = t({ id: "shell.cli.adrift", defaultMessage: "Move brr to Applications first", description: "Heading of the command line tool dialog on a Mac when the app runs from its disk image; brr is the app's name, Applications the folder of macOS for apps." });
        says = { id: "shell.cli.adrift.says", defaultMessage: "The app is running from its disk image, or from a temporary copy that macOS made, so a link to its tool would not last. Drag brr into the Applications folder, open it from there and choose Command Line Tool… again.", description: "Sentences under the heading of the command line tool dialog on a Mac when the app runs from its disk image; brr is the app's name, Command Line Tool… the entry of the menu." };
      } else {
        says = path
          ? { id: "shell.cli.absent.path", defaultMessage: "Install adds the folder of the command line tool, {place}, to the Path variable of your account, where a terminal finds it. Nothing else changes.", description: "Sentences under the heading of the command line tool dialog on Windows, before Install is chosen; Install is the dialog's button, {place} the folder of the tool, Path the name of the variable of Windows." }
          : { id: "shell.cli.absent.link", defaultMessage: "Install puts a link to the command line tool at {place}, where a terminal finds it. Nothing else changes.", description: "Sentences under the heading of the command line tool dialog on a Mac and on Linux, before Install is chosen; Install is the dialog's button, {place} the full path of the link." };
      }
      $("cli-title").replaceChildren(branded(title));
      $("cli-says").replaceChildren(told(says, tool));
      if (offer && tool.admin) {
        $("cli-says").append(" ", t({ id: "shell.cli.admin", defaultMessage: "macOS asks for an administrator's password, because that folder belongs to the system.", description: "Sentence added in the command line tool dialog on a Mac, before Install is chosen, when the folder the link goes in can only be changed by an administrator." }));
      }
      const more = [];
      if (offer && tool.by_hand) {
        more.push(toCopy(path
          ? { id: "shell.cli.hand.path", defaultMessage: "Or add that folder to Path by hand: search the Start menu for “environment variables” and edit the ones of your account.", description: "Sentence of the command line tool dialog on Windows, over the folder to copy; says how to do by hand what Install does; Path is the name of the variable of Windows." }
          : { id: "shell.cli.hand.link", defaultMessage: "Or run this in a terminal:", description: "Sentence of the command line tool dialog on a Mac and on Linux, over the command that does by hand what Install does." }, tool.by_hand));
      }
      if ((offer || tool.state === "ready") && !tool.searched && tool.profile) {
        more.push(toCopy({ id: "shell.cli.profile", defaultMessage: "Terminals may not search {folder} yet. Many systems add it at the next login; if brr is still not found then, add this line to {file}:", description: "Sentence of the command line tool dialog on Linux, over a line to copy, when the folder of the tool or of its link is not on the path of terminals; {folder} is that folder, brr what is typed, {file} the file of the user's shell, such as ~/.bashrc." }, tool.profile.line, tool.profile));
      }
      $("cli-more").replaceChildren(...more);
      $("cli-problem").textContent = problem;
      $("cli-install").hidden = !offer;
      $("cli-remove").hidden = tool.state !== "ready" || tool.fixed;
      $("cli-close").classList.toggle("primary", !offer);
      if (cliDialog.open) main().focus();
    };
    const step = (name) => async () => {
      // The system may ask for a password: until it has its answer, nothing else is asked.
      const buttons = [$("cli-install"), $("cli-remove")];
      buttons.forEach((button) => { button.disabled = true; });
      const reply = await api(`cli/${name}`, {}).catch(() => ({ failed: true }));
      buttons.forEach((button) => { button.disabled = false; });
      if (reply.state) show(reply, reply.error || "");
      else $("cli-problem").textContent = reply.error || "";
    };
    $("cli-install").onclick = step("install");
    $("cli-remove").onclick = step("remove");
    $("cli-close").onclick = () => cliDialog.close();

    const tool = await api("cli").catch(() => ({ failed: true }));
    if (tool.failed) return; // an app without its tool has no such entry in the menu
    show(tool);
    if (!cliDialog.open) cliDialog.showModal();
    main().focus();
  }
  onMenu({ about, updates, cli });

  /**
   * The window shows the pages larger or smaller, as a browser does: ⌘+ and
   * ⌘− (Ctrl on Windows) step through a browser's sizes, ⌘0 is the actual
   * size. The shell does it and keeps the size for the next run. Not for a
   * plain browser, which zooms by itself.
   */
  function zoomKeys() {
    const changes = { "=": "in", "+": "in", "-": "out", "_": "out", "0": "reset" };
    document.addEventListener("keydown", (e) => {
      const change = changes[e.key];
      if (!change || !(MAC ? e.metaKey : e.ctrlKey) || e.altKey) return;
      e.preventDefault();
      api("zoom", { change });
    });
  }

  // ------------------------------------------------------------------- tags --
  // The tags a rule can write into a file, as the list and the steps name
  // them. The engine names each one as the token that reads it.
  const TAGS = {
    "audio.title": t({ id: "tag.title", defaultMessage: "Title", description: "Name of a tag of a music file, where the list shows what a rule writes into the file (Title: old → new) and in the list of tags of the step that writes one: the title of the song." }),
    "audio.artist": t({ id: "tag.artist", defaultMessage: "Artist", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: who performs the song." }),
    "audio.album": t({ id: "tag.album", defaultMessage: "Album", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the album the song is on." }),
    "audio.album_artist": t({ id: "tag.album_artist", defaultMessage: "Album artist", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the artist of the whole album." }),
    "audio.composer": t({ id: "tag.composer", defaultMessage: "Composer", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: who wrote the music." }),
    "audio.genre": t({ id: "tag.genre", defaultMessage: "Genre", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the kind of music, such as Rock." }),
    "audio.year": t({ id: "tag.year", defaultMessage: "Year", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the year the song came out." }),
    "audio.track": t({ id: "tag.track", defaultMessage: "Track", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the number of the song on its album, as in 3 or 3/12." }),
    "audio.disc": t({ id: "tag.disc", defaultMessage: "Disc", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the number of the disc of an album of several." }),
    "audio.bpm": t({ id: "tag.bpm", defaultMessage: "Beats per minute", description: "Name of a tag of a music file, where the list shows what a rule writes into the file and in the list of tags of the step that writes one: the tempo of the song (BPM)." }),
  };
  const tagName = (field) => TAGS[field] || field;

  /**
   * Asks a yes or no before a run, in the dialog that the two questions
   * below share, and answers whether to go on. skip, where it is given,
   * runs when the yes comes with "Do not ask again" ticked: without it the
   * dialog shows no such box. The keyboard starts on the yes, or with
   * careful on the no: Return and Escape both leave things as they are then.
   */
  let confirmDialog;
  function confirmRun({ title, says, yes, skip, careful }) {
    if (!confirmDialog) {
      confirmDialog = el("dialog", "confirm");
      confirmDialog.setAttribute("aria-labelledby", "confirm-title");
      confirmDialog.setAttribute("aria-describedby", "confirm-says");
      confirmDialog.innerHTML = `
        <h2 id="confirm-title"></h2>
        <p id="confirm-says"></p>
        <div class="line">
          <label><input type="checkbox" id="confirm-skip"><span>${t({ id: "shell.confirm_update.skip", defaultMessage: "Do not ask again", description: "Checkbox of the dialog that asks before the rules write into the files: ticked, the dialog is not shown the next times." })}</span></label>
          <span class="spacer"></span>
          <button id="confirm-no">${t({ id: "shell.confirm_update.no", defaultMessage: "Cancel", description: "Button of the dialogs that ask before a rename, as when the rules write into the files or the list of files is not complete: closes the dialog, and nothing is written or renamed." })}</button>
          <button id="confirm-yes" class="primary"></button>
        </div>`;
      document.body.append(confirmDialog);
    }
    const $ = (id) => confirmDialog.querySelector(`#${id}`);
    $("confirm-title").textContent = title;
    $("confirm-says").textContent = says;
    $("confirm-yes").textContent = yes;
    $("confirm-skip").checked = false;
    $("confirm-skip").closest("label").hidden = !skip;
    return new Promise((resolve) => {
      // A button answers at once. The dialog's close event is not waited
      // for: WebView2 sends it with the next picture it draws, and a window
      // that is out of sight draws none.
      const answer = (go) => {
        if (go && skip && $("confirm-skip").checked) skip();
        confirmDialog.close();
        resolve(go);
      };
      $("confirm-yes").onclick = () => answer(true);
      $("confirm-no").onclick = () => answer(false);
      // Escape closes it too, and is a no. An event that comes while the
      // dialog is open is that of an earlier question.
      confirmDialog.onclose = () => { if (!confirmDialog.open) resolve(false); };
      confirmDialog.showModal();
      $(careful ? "confirm-no" : "confirm-yes").focus();
    });
  }

  /**
   * Asks before a run that writes into the files: a name is put back by
   * hand if need be, what a file held is not. It answers whether to go on.
   * "Do not ask again" is kept with the layout, and only with a yes: see
   * Layout in gui/app.go.
   */
  function confirmUpdate(count) {
    if (layout.skip_update_warning) return Promise.resolve(true);
    return confirmRun({
      title: plural(count,
        { id: "shell.confirm_update.title.one", defaultMessage: "Update the content of {n} file?", description: "Singular of the title of the dialog that asks before the rules write into the files; {n} is the number of files written into, here 1." },
        { id: "shell.confirm_update.title.many", defaultMessage: "Update the content of {n} files?", description: "Plural of the title of the dialog that asks before the rules write into the files; {n} is the number of files written into." }),
      says: t({ id: "shell.confirm_update.says", defaultMessage: "This operation will update the content of the files. Make sure you have a backup.", description: "Warning in the dialog that asks before the rules write into the files themselves, as when they write the tags of songs; a backup is a copy of the files kept elsewhere." }),
      yes: label({ id: "shell.confirm_update.yes", defaultMessage: "Update", description: "Main button of the dialog that asks before the rules write into the files: goes on, so the files are written into and renamed (verb)." }),
      skip: () => keep({ skip_update_warning: true }),
    });
  }

  /**
   * Asks before a run over a list that is not whole: part of the folder
   * could not be read, and reason says which. What is listed can be renamed
   * all the same, but the items that are missing get no new name and take
   * no number, so the names may not come out as the user means them. yes is
   * what the button of the run reads. There is no "Do not ask again": each
   * such list is asked about, and the keyboard starts on Cancel, so the key
   * that asked for the rename does not also answer the question.
   */
  function confirmIncomplete(reason, yes) {
    return confirmRun({
      title: t({ id: "shell.confirm_incomplete.title", defaultMessage: "The list is not complete", description: "Title of the dialog that asks before a rename when a folder, or an item in one, could not be read, so that some items are missing from the list of files." }),
      says: t({ id: "shell.confirm_incomplete.says", defaultMessage: "{reason}. Items that are not listed keep their names, and take no number.", description: "Text of the dialog that asks before a rename when the list of files is not complete; {reason} is a sentence without its full stop that says what could not be read, such as “Cannot read /music/album: permission denied”. Number: the counter that the rules put in the names." }, { reason }),
      yes,
      careful: true,
    });
  }

  /**
   * Lists what the selected file holds inside and the app reads: the tags of
   * a song, what a camera wrote in a photo, the title of a document. Each
   * is named, and beside its value stands the token that reads it in a
   * rule. Opened from the file's context menu: Show File Tags.
   */
  let tagsDialog;
  async function fileTags() {
    const reply = await api("tags", {});
    if (!tagsDialog) {
      tagsDialog = el("dialog", "file-tags");
      tagsDialog.setAttribute("aria-labelledby", "tags-title");
      tagsDialog.setAttribute("aria-describedby", "tags-says");
      tagsDialog.innerHTML = `
        <h2 id="tags-title"></h2>
        <p id="tags-says">${t({ id: "shell.file_tags.says", defaultMessage: "Only supported tags are shown.", description: "Line under the title of the dialog that lists the tags of a file, such as the title and the artist of a song: the file may hold other tags, which the app does not read." })}</p>
        <div class="tags" id="tags-list"></div>
        <div class="line">
          <span class="spacer"></span>
          <button id="tags-close" class="primary">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
        </div>`;
      document.body.append(tagsDialog);
      tagsDialog.querySelector("#tags-close").onclick = () => tagsDialog.close();
    }
    const $ = (id) => tagsDialog.querySelector(`#${id}`);
    $("tags-title").textContent = reply.name
      ? t({ id: "shell.file_tags.title", defaultMessage: "Tags of {name}", description: "Title of the dialog that lists the tags of a file; {name} is the name of the file." }, { name: reply.name })
      : t({ id: "shell.file_tags.title.none", defaultMessage: "File tags", description: "Title of the dialog that lists the tags of a file, when the file could not be read." });
    const list = $("tags-list");
    list.replaceChildren();
    const groups = reply.groups || [];
    if (!groups.length) {
      const none = el("p", "none");
      none.textContent = reply.error || t({ id: "shell.file_tags.none", defaultMessage: "No supported tags were found in this file.", description: "Shown in the dialog that lists the tags of a file when the app reads nothing from inside the file: it is of a kind it does not read, or it holds no tags." });
      list.append(none);
    }
    for (const group of groups) {
      const title = el("h3");
      title.textContent = group.title;
      const rows = el("dl");
      for (const tag of group.tags) {
        const name = el("dt", "", tag.label), value = el("dd", "", tag.value), token = el("dd", "token");
        name.title = tag.help;
        token.append(el("code", "", `{${tag.token}}`));
        token.title = t({ id: "shell.file_tags.token", defaultMessage: "The token that reads this tag in a rule", description: "Tooltip of the token in braces shown beside each tag in the dialog that lists the tags of a file: typed into a rule, it stands for the tag's value." });
        rows.append(name, value, token);
      }
      list.append(title, rows);
    }
    if (!tagsDialog.open) tagsDialog.showModal();
    $("tags-close").focus();
  }

  /**
   * Names the files that did not get back what they held before the rules
   * wrote into them. An undo holds what a file would be against the sum of
   * the file as it was, and leaves a file that would not come out the same
   * as it found it. `files` are those of the answer to a rename or an undo:
   * each has its name and the reason.
   */
  let unrestoredDialog;
  function unrestored(files) {
    if (!unrestoredDialog) {
      unrestoredDialog = el("dialog", "unrestored");
      unrestoredDialog.setAttribute("aria-labelledby", "unrestored-title");
      unrestoredDialog.setAttribute("aria-describedby", "unrestored-says");
      unrestoredDialog.innerHTML = `
        <h2 id="unrestored-title">${t({ id: "shell.unrestored.title", defaultMessage: "Something went wrong", description: "Title of the dialog shown after an undo, or after a run that failed, could not give some files back what they held before the rules wrote into them: an error that is not expected." })}</h2>
        <p id="unrestored-says"></p>
        <ul id="unrestored-list"></ul>
        <div class="line">
          <span class="spacer"></span>
          <button id="unrestored-close" class="primary">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
        </div>`;
      document.body.append(unrestoredDialog);
      unrestoredDialog.querySelector("#unrestored-close").onclick = () => unrestoredDialog.close();
    }
    const $ = (id) => unrestoredDialog.querySelector(`#${id}`);
    $("unrestored-says").textContent = plural(files.length,
      { id: "shell.unrestored.says.one", defaultMessage: "A file could not be restored to its original state and was left as it is.", description: "Singular of the sentence under the title of the dialog that names the files an undo could not give back what they held before the rules wrote into them; the file follows. It still holds what was written into it." },
      { id: "shell.unrestored.says.many", defaultMessage: "Some files could not be restored to their original state and were left as they are.", description: "Plural of the sentence under the title of the dialog that names the files an undo could not give back what they held before the rules wrote into them; the list of the files follows. They still hold what was written into them." });
    $("unrestored-list").replaceChildren(...files.map((file) => {
      const item = el("li");
      item.append(el("span", "name", file.name), el("span", "why", file.reason));
      return item;
    }));
    if (!unrestoredDialog.open) unrestoredDialog.showModal();
    $("unrestored-close").focus();
  }

  return {
    MAC, WIN, el, keepInside, api, lang, t, plural, label, cased, localize, untranslated,
    restore, keep, modeSwitcher, transfer, onMenu, onEdit, about, updates, cli, branded, zoomKeys, busyMark, tagName, TAGS, confirmUpdate, confirmIncomplete, fileTags, unrestored,
  };
})();
