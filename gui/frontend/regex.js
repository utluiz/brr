// The pattern editor: the dialog that the button with three dots after a
// field for a regular expression opens. It holds the pattern, tries it on
// the names of the folder as it is typed, and offers three ways to one:
//
//   Library   the patterns the app holds, searched as the words are typed
//   Online    libraries on the internet that anyone may search without an
//             account: the browser opens the one chosen, with the words typed
//   AI        a model writes the pattern from a request in plain words: the
//             models, the keys and the choice of Create with AI (/assist.js)
//
// Nothing changes until "Use This Pattern": the pattern is then written
// into the field, as if it had been typed there. See gui/regex.go.
//
// Every mode loads this file after /assist.js.

const regexEditor = (() => {
  const { el, api, t, plural, cased } = shell;
  const TABS = ["library", "online", "ai"];

  let dialog;        // built at the first use, and kept: the search and the request stay in it
  let field;         // the field the pattern is written into once it is taken
  let context = {};  // what the field's pattern is for: see reads in /panels.js
  let taken;         // what gets the new state when rules are taken in Create with AI, opened from here
  let state = { online: [], sources: [], patterns: 0 }; // what the session says of the libraries
  let models = [];   // the picker's entries, as Create with AI lists them
  let notice;        // "Charges may apply", beside the picker: see charges in /assist.js
  let tab = "library";
  let tried;         // what the pattern finds in the names, as the session answered last
  let trying;        // the timer that waits for the typing to pause
  let pending;       // the answer that is on its way
  let tries = 0, searches = 0, asks = 0; // an answer to a question that is no longer the last one is dropped
  let asking = false; // a model is writing a pattern

  const $ = (id) => dialog.querySelector(`#regex-${id}`);
  const chosen = () => models.find((m) => m.id === $("model").value);
  const site = () => state.online.find((o) => o.id === $("site").value);
  const noAnswer = () => t({ id: "assist.problem.no_answer", defaultMessage: "The request did not get through.", description: "Shown in the AI dialog when a request to the app itself gets no answer at all." });

  function build() {
    dialog = el("dialog", "regex");
    dialog.setAttribute("aria-labelledby", "regex-title");
    dialog.innerHTML = `
      <h2 id="regex-title">${t({ id: "regex.title", defaultMessage: "Pattern Editor", description: "Title of the dialog that the button with three dots after a field for a regular expression opens; a pattern is a regular expression." })}</h2>
      <p id="regex-for"></p>
      <div class="line">
        <label for="regex-pattern">${t({ id: "regex.pattern", defaultMessage: "Pattern", description: "Label of the field of the pattern editor that holds the regular expression being edited." })}</label>
        <input id="regex-pattern" type="text" spellcheck="false" autocomplete="off"
          title="${t({ id: "regex.pattern.tip", defaultMessage: "The regular expression; what it finds is marked in the names below as you type", description: "Tooltip of the Pattern field of the pattern editor." })}">
      </div>
      <p id="regex-status" role="status"></p>
      <div id="regex-names" class="names" tabindex="0" aria-label="${t({ id: "regex.names.aria", defaultMessage: "The names, with what the pattern finds marked", description: "Name, for screen readers, of the list of file names in the pattern editor." })}"></div>
      <div id="regex-tabs" class="tabs" role="tablist" aria-label="${t({ id: "regex.tabs.aria", defaultMessage: "Where a pattern comes from", description: "Name, for screen readers, of the row of tabs in the pattern editor: Library, Online and AI." })}">
        <button class="tab" role="tab" id="regex-tab-library" aria-controls="regex-library">${t({ id: "regex.tab.library", defaultMessage: "Library", description: "Tab of the pattern editor: the collection of ready-made patterns that the app holds." })}</button>
        <button class="tab" role="tab" id="regex-tab-online" aria-controls="regex-online">${t({ id: "regex.tab.online", defaultMessage: "Online", description: "Tab of the pattern editor: libraries of patterns on the internet." })}</button>
        <button class="tab" role="tab" id="regex-tab-ai" aria-controls="regex-ai">${t({ id: "regex.tab.ai", defaultMessage: "AI", description: "Tab of the pattern editor: an AI model writes the pattern from a request in plain words." })}</button>
      </div>
      <section id="regex-library" role="tabpanel" aria-labelledby="regex-tab-library">
        <input id="regex-search" type="search" spellcheck="false" autocomplete="off"
          aria-label="${t({ id: "regex.library.search.aria", defaultMessage: "Search the library", description: "Name, for screen readers, of the search field of the Library tab of the pattern editor." })}">
        <div id="regex-found" class="entries"></div>
        <p id="regex-library-says" role="status"></p>
      </section>
      <section id="regex-online" role="tabpanel" aria-labelledby="regex-tab-online" hidden>
        <div class="line">
          <select id="regex-site" aria-label="${t({ id: "regex.online.site.aria", defaultMessage: "Library to search", description: "Name, for screen readers, of the dropdown of the Online tab of the pattern editor that chooses a library on the internet." })}"></select>
          <input id="regex-online-search" type="search" spellcheck="false" autocomplete="off"
            placeholder="${t({ id: "regex.online.hint", defaultMessage: "Words to search for, such as “date”", description: "Shown in the empty search field of the Online tab of the pattern editor. The libraries on the internet are in English: a translation keeps the example word in English and says so." })}"
            aria-label="${t({ id: "regex.online.search.aria", defaultMessage: "Words to search the library for", description: "Name, for screen readers, of the search field of the Online tab of the pattern editor." })}">
          <button id="regex-online-open">${t({ id: "regex.online.open", defaultMessage: "Open in Browser", description: "Button of the Online tab of the pattern editor; opens the chosen library's own search page in the web browser, with the words typed beside it." })}</button>
        </div>
        <p id="regex-online-about"></p>
        <p id="regex-online-note"></p>
        <p id="regex-online-says" role="alert"></p>
      </section>
      <section id="regex-ai" role="tabpanel" aria-labelledby="regex-tab-ai" hidden>
        <textarea id="regex-ask" rows="2" spellcheck="false"
          aria-label="${t({ id: "regex.ai.request.aria", defaultMessage: "What the pattern should find", description: "Name, for screen readers, of the field of the AI tab of the pattern editor where the request is typed." })}"
          title="${t({ id: "regex.ai.request.tip", defaultMessage: "Return creates the pattern; Shift+Return starts a new line", description: "Tooltip of the request field of the AI tab of the pattern editor; Return is the key also called Enter." })}"
          placeholder="${t({ id: "regex.ai.request.hint", defaultMessage: "Say what the pattern should find. For example: the year in brackets at the end", description: "Example of a request, shown in the empty request field of the AI tab of the pattern editor." })}"></textarea>
        <div class="line">
          <label for="regex-model">${t({ id: "assist.model", defaultMessage: "Model", description: "Label of the dropdown of the AI dialog that chooses the AI model that writes the rules." })}</label>
          <select id="regex-model"></select>
          <span id="regex-note"></span>
          <span id="regex-working" role="status" hidden>${t({ id: "assist.working", defaultMessage: "Working…", description: "Shown in the AI dialog in place of the Create Rules button while the model writes the rules." })}</span>
          <button id="regex-stop" hidden>${t({ id: "assist.stop", defaultMessage: "Stop", description: "Button of the AI dialog, shown while the model works; ends the request before it is answered." })}</button>
          <button id="regex-create">${t({ id: "regex.ai.create", defaultMessage: "Create Pattern", description: "Button of the AI tab of the pattern editor; asks the chosen model to write a pattern for the request typed above it." })}</button>
        </div>
        <div class="line" id="regex-setup" hidden>
          <span id="regex-setup-says"></span>
          <button id="regex-setup-open">${t({ id: "regex.ai.setup.open", defaultMessage: "Set Up…", description: "Button of the AI tab of the pattern editor beside a model that is not ready; opens the Create with AI dialog, where a model is downloaded or given its key." })}</button>
        </div>
        <div id="regex-explained" hidden>
          <span id="regex-says-label">${t({ id: "regex.ai.says.label", defaultMessage: "Explanation from the model for the last pattern it wrote:", description: "Label in the AI tab of the pattern editor, above the sentence in which the model explains the pattern it wrote; shown once a model has answered." })}</span>
          <p id="regex-says" aria-labelledby="regex-says-label"></p>
        </div>
        <p id="regex-ai-problem" role="alert"></p>
      </section>
      <div class="line">
        <span class="spacer"></span>
        <button id="regex-cancel">${t({ id: "regex.cancel", defaultMessage: "Cancel", description: "Button of the pattern editor; closes it and leaves the field as it was." })}</button>
        <button id="regex-take" class="primary">${t({ id: "regex.take", defaultMessage: "Use This Pattern", description: "Main button of the pattern editor; writes the pattern into the field the editor was opened from." })}</button>
      </div>`;
    document.body.append(dialog);
    $("working").prepend(shell.busyMark(), " "); // the app's mark at work, as in Create with AI
    notice = assist.charges(dialog, "regex-charges", "pattern");
    $("model").after(notice.button);
    for (const id of ["take", "create", "setup-open", "online-open"]) $(id).textContent = cased($(id).textContent);

    $("pattern").oninput = () => { pressed(); tryLater(); };
    $("pattern").onkeydown = (e) => { if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) take(); };
    $("cancel").onclick = () => dialog.close();
    $("take").onclick = take;

    for (const id of TABS) $(`tab-${id}`).onclick = () => { select(id); ({ library: $("search"), online: $("online-search"), ai: $("ask") })[id].focus(); };
    // Among the tabs the arrow keys move, as in a row of tabs anywhere.
    $("tabs").onkeydown = (e) => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (!step) return;
      const shown = TABS.filter((id) => !$(`tab-${id}`).hidden);
      select(shown[(shown.indexOf(tab) + step + shown.length) % shown.length]);
      $(`tab-${tab}`).focus();
      e.preventDefault();
    };

    let typing;
    $("search").oninput = () => { clearTimeout(typing); typing = setTimeout(search, 120); };

    $("site").onchange = () => { $("online-says").textContent = ""; showOnline(); };
    $("online-search").onkeydown = (e) => { if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) openOnline(); };
    $("online-open").onclick = openOnline;

    $("model").onchange = () => { $("ai-problem").textContent = ""; showAI(); };
    $("ask").oninput = showAI;
    $("ask").onkeydown = (e) => {
      // Return asks; with Shift it starts a new line. Not the Return that ends a composed character.
      if (e.key !== "Enter" || e.shiftKey || e.isComposing || e.keyCode === 229) return;
      e.preventDefault();
      if (!$("create").disabled) create();
    };
    $("create").onclick = create;
    $("stop").onclick = () => api("assist/stop", {});
    // A model is set up where it always is: Create with AI opens on it, over
    // this dialog. Rules taken there replace the ones this pattern was for.
    $("setup-open").onclick = () => assist.open((now) => { dialog.close(); taken?.(now); }, {
      model: $("model").value,
      closed: async () => { if (dialog.open) readModels(await api("assist")); },
    });

    // Closed, by a button or by Escape: a model that is still working is stopped.
    dialog.addEventListener("close", () => {
      clearTimeout(trying);
      trying = null;
      if (asking) api("assist/stop", {});
      asking = false;
      asks++;
    });
  }

  // ------------------------------------------------------------------- tabs --

  function select(name) {
    tab = $(`tab-${name}`).hidden ? "library" : name;
    for (const id of TABS) {
      $(`tab-${id}`).setAttribute("aria-selected", String(id === tab));
      $(`tab-${id}`).tabIndex = id === tab ? 0 : -1;
      $(id).hidden = id !== tab;
    }
  }

  // ---------------------------------------------------------------- the try --
  // The session tries the pattern on the names with the engine that renames,
  // so what is marked here is what a rule finds.

  const PART = {
    name: () => t({ id: "regex.for.name", defaultMessage: "The pattern is tried on each name without its extension.", description: "Line under the title of the pattern editor, when the field's rule works on the name of a file without its extension." }),
    extension: () => t({ id: "regex.for.extension", defaultMessage: "The pattern is tried on the extension of each name.", description: "Line under the title of the pattern editor, when the field's rule works on the extension of a file only." }),
    full: () => t({ id: "regex.for.full", defaultMessage: "The pattern is tried on each whole name, with its extension.", description: "Line under the title of the pattern editor, when the field's rule works on the whole name of a file." }),
  };

  function tryLater() {
    clearTimeout(trying);
    trying = setTimeout(tryNow, 150);
  }

  function tryNow() {
    clearTimeout(trying);
    trying = null;
    const mine = ++tries;
    pending = api("regex/try", { pattern: $("pattern").value, target: context.target || "name", ignore_case: !!context.ignoreCase })
      .catch(() => ({ failed: true, error: noAnswer() }))
      .then((reply) => {
        if (mine === tries && dialog.open) {
          tried = reply;
          showTried();
        }
        return reply;
      });
    return pending;
  }

  /** A name as the pattern meets it: what it finds is marked, and what it is not tried on recedes. */
  function nameRow(name, dim) {
    const row = el("div", name.found || !dim ? "name" : "name none");
    if (name.before) row.append(el("span", "rest", name.before));
    // A match of no characters, as ^ finds one, is a mark between two characters.
    for (const piece of name.pieces) row.append(piece.match ? el("mark", piece.text ? "" : "point", piece.text) : piece.text);
    if (name.after) row.append(el("span", "rest", name.after));
    return row;
  }

  function showTried() {
    const pattern = $("pattern").value, status = $("status");
    const bad = tried.failed ? tried.error || noAnswer() : tried.problem || "";
    status.classList.toggle("bad", !!bad);
    $("names").replaceChildren(...(tried.names || []).map((name) => nameRow(name, pattern && !bad)));
    if (bad) status.textContent = bad;
    else if (!tried.total) status.textContent = t({ id: "regex.status.no_names", defaultMessage: "The folder holds no names to try the pattern on.", description: "Status line of the pattern editor when the folder shown in the window is empty." });
    else if (!pattern) status.textContent = t({ id: "regex.status.empty", defaultMessage: "Type a pattern, or pick one below: what it finds is marked in these names.", description: "Status line of the pattern editor while the Pattern field is empty; the names are listed under it and the tabs with patterns to pick stand below." });
    else {
      status.textContent = [
        tried.all
          ? plural(tried.total,
            { id: "regex.status.found.all.one", defaultMessage: "Found in {found} of {n} name in the folder.", description: "Singular of the status line of the pattern editor: in how many names the pattern finds something; {found} is 0 or 1, {n} is 1." },
            { id: "regex.status.found.all.many", defaultMessage: "Found in {found} of {n} names in the folder.", description: "Plural of the status line of the pattern editor: in how many names of the folder the pattern finds something; {found} and {n} are numbers." }, { found: tried.found })
          : plural(tried.total,
            { id: "regex.status.found.selected.one", defaultMessage: "Found in {found} of {n} selected name.", description: "Singular of the status line of the pattern editor when items are selected in the list: in how many of them the pattern finds something; {found} is 0 or 1, {n} is 1." },
            { id: "regex.status.found.selected.many", defaultMessage: "Found in {found} of {n} selected names.", description: "Plural of the status line of the pattern editor when items are selected in the list: in how many of them the pattern finds something; {found} and {n} are numbers." }, { found: tried.found }),
        tried.truncated ? t({ id: "regex.status.truncated", defaultMessage: "The first {n} are listed.", description: "Added to the status line of the pattern editor when there are more names than the list shows; {n} is how many it shows." }, { n: tried.names.length }) : "",
        tried.groups ? plural(tried.groups,
          { id: "regex.status.groups.one", defaultMessage: "The pattern has {n} capturing group.", description: "Singular, added to the status line of the pattern editor: the pattern has one capturing group, a part in round brackets whose match a replacement can use; {n} is 1." },
          { id: "regex.status.groups.many", defaultMessage: "The pattern has {n} capturing groups.", description: "Plural, added to the status line of the pattern editor: how many capturing groups the pattern has, the parts in round brackets whose matches a replacement can use; {n} is a number." }) : "",
      ].filter(Boolean).join(" ");
    }
    showTake();
  }

  const showTake = () => { $("take").disabled = asking || !$("pattern").value || !!(tried?.problem || tried?.failed); };

  /** Puts a pattern in the field: one of a library, or the one a model wrote. */
  function use(pattern) {
    $("pattern").value = pattern;
    pressed();
    return tryNow();
  }

  /** The entry whose pattern the field holds shows as chosen. */
  function pressed() {
    for (const row of dialog.querySelectorAll(".entry")) row.setAttribute("aria-pressed", String(row.pattern === $("pattern").value));
  }

  async function take() {
    const pattern = $("pattern").value, into = field;
    if (!pattern || asking) return;
    // What the session said of an earlier text does not count for this one.
    const answer = await (trying ? tryNow() : pending);
    if (answer?.problem || answer?.failed || $("pattern").value !== pattern || !dialog.open) return;
    dialog.close();
    if (!into.isConnected) return;
    into.value = pattern;
    into.dispatchEvent(new Event("input", { bubbles: true }));
    into.focus();
  }

  // ---------------------------------------------------------------- entries --

  /** Lists patterns of the library. A click puts one in the Pattern field. */
  function list(box, entries) {
    box.replaceChildren(...entries.map((e) => {
      const row = el("button", "entry");
      row.type = "button";
      row.pattern = e.pattern;
      row.append(el("span", "title", e.title), el("span", "from", e.from), el("code", "", e.pattern));
      if (e.description) row.append(el("span", "about", e.description));
      row.onclick = () => use(e.pattern);
      return row;
    }));
    box.scrollTop = 0;
    pressed();
  }

  // ---------------------------------------------------------------- library --

  async function search() {
    const mine = ++searches, query = $("search").value.trim();
    let reply;
    try {
      reply = await api(`regex/library?q=${encodeURIComponent(query)}`);
    } catch (e) {
      reply = { failed: true };
    }
    if (mine !== searches) return;
    const entries = reply.entries || [];
    list($("found"), entries);
    $("library-says").textContent = reply.failed ? noAnswer()
      : !entries.length ? t({ id: "regex.library.none", defaultMessage: "The library has nothing for “{query}”. Try other words.", description: "Shown in the Library tab of the pattern editor when no pattern fits the search; {query} is what was typed." }, { query })
      : reply.total > entries.length ? t({ id: "regex.library.more", defaultMessage: "The first {shown} of {total} are listed: more words narrow the search.", description: "Shown under the list of the Library tab of the pattern editor when more patterns fit than it lists; {shown} and {total} are numbers." }, { shown: entries.length, total: reply.total })
      : state.sources.length > 1 ? t({ id: "regex.library.sources", defaultMessage: "Collected from {sources}.", description: "Shown under the list of the Library tab of the pattern editor; {sources} lists the open-source collections the patterns come from, by name, separated by commas." }, { sources: state.sources.map((s) => s.name).join(", ") })
      : "";
  }

  // ----------------------------------------------------------------- online --
  // A library on the internet is searched on its own page: the browser
  // opens it with the words that were typed, and the app asks it nothing.
  // The tab says where the words go.

  function showOnline() {
    const at = site();
    if (!at) return;
    $("online-about").textContent = at.about;
    $("online-note").textContent = t({ id: "regex.online.note", defaultMessage: "The browser opens {host} with the search you typed. A pattern you find there can be pasted into the Pattern field above, to try it on the names. Some results may be written for another kind of regular expression.", description: "Note of the Online tab of the pattern editor, under the sentence about the chosen library; {host} is the library's internet name, such as regex101.com." }, { host: at.host });
  }

  async function openOnline() {
    let reply;
    try {
      reply = await api("regex/online/open", { library: $("site").value, query: $("online-search").value.trim() });
    } catch (e) {
      reply = { failed: true, error: noAnswer() };
    }
    $("online-says").textContent = reply.failed ? reply.error : "";
  }

  // --------------------------------------------------------------------- AI --
  // The models are those of Create with AI, with the keys and the choice
  // made there, and the one asked here is the one it offers first next time.

  function readModels(reply) {
    models = reply.models || [];
    assist.fill($("model"), reply);
    $("tab-ai").hidden = !$("model").options.length;
    if (tab === "ai") select(tab);
    showAI();
  }

  function showAI() {
    const model = chosen(), ready = model?.state === "ready";
    $("note").textContent = model?.service ? assist.sends(model) : model?.note || "";
    notice.show(model);
    $("model").disabled = asking;
    $("setup").hidden = !model || ready;
    if (model && !ready) $("setup-says").textContent = t({ id: "regex.ai.setup", defaultMessage: "{name} is not ready to use yet. It is set up in Create with AI.", description: "Line of the AI tab of the pattern editor for a chosen model that needs a download, a key or other setting up first; {name} is the model's name, and Create with AI is the dialog that the button beside the line opens." }, { name: model.name });
    $("create").disabled = asking || !ready || !$("ask").value.trim();
    $("create").hidden = asking;
    $("working").hidden = $("stop").hidden = !asking;
    showTake();
  }

  /** Shows what the model said of its pattern, under the label that says whose words they are; nothing while there are none. */
  function explain(says) {
    $("says").textContent = says;
    $("explained").hidden = !says;
  }

  async function create() {
    const mine = ++asks;
    asking = true;
    $("ai-problem").textContent = "";
    explain("");
    showAI();
    let reply;
    try {
      reply = await api("regex/suggest", { text: $("ask").value, model: $("model").value, use: context.use || "replace", target: context.target || "name" });
    } catch (e) {
      reply = { failed: true, error: noAnswer() };
    }
    if (mine !== asks) return; // closed meanwhile: the answer is for a field that is gone
    asking = false;
    if (reply.failed) $("ai-problem").textContent = reply.error;
    else {
      explain(reply.says || "");
      use(reply.pattern);
    }
    showAI();
  }

  /**
   * Opens the editor for a field. about says what the field's pattern is
   * for: target, the part of a name it is tried on ("name", "extension" or
   * "full"); use, what the rule does with it; ignoreCase. onTaken gets the
   * new state when rules are taken in Create with AI, opened from here.
   */
  async function open(input, about, onTaken) {
    if (!dialog) build();
    if (dialog.open) return;
    const [libraries, ai] = await Promise.all([api("regex"), api("assist")]);
    if (dialog.open) return;
    field = input;
    context = about || {};
    taken = onTaken;
    state = { online: [], sources: [], ...libraries };
    state.online = state.online || [];
    tried = null;
    $("pattern").value = input.value;
    $("for").textContent = [(PART[context.target] || PART.name)(),
      context.ignoreCase ? t({ id: "regex.for.ignore_case", defaultMessage: "Upper and lower case count as the same.", description: "Added to the line under the title of the pattern editor when the field's rule ignores the case of letters." }) : ""].join(" ").trim();
    $("ai-problem").textContent = "";
    explain("");
    $("search").placeholder = t({ id: "regex.library.search", defaultMessage: "Search {n} patterns: date, number, brackets…", description: "Shown in the empty search field of the Library tab of the pattern editor; {n} is how many patterns the library holds. The three words are examples of what to search for: the library's texts are in English only, so a translation keeps the three words in English and says that the search is in English." }, { n: state.patterns.toLocaleString(shell.lang) });
    const was = $("site").value;
    $("site").replaceChildren(...state.online.map((o) => {
      const option = el("option", "", o.name);
      option.value = o.id;
      return option;
    }));
    if (state.online.some((o) => o.id === was)) $("site").value = was;
    $("tab-online").hidden = !state.online.length;
    dialog.showModal();
    $("model").replaceChildren(); // the model that was asked last, here or in Create with AI, and not the one this dialog showed last
    readModels(ai);
    select(tab);
    showOnline();
    search();
    tryNow();
    $("pattern").focus();
    $("pattern").select();
  }

  return { open };
})();
