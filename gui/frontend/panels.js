// Shared by the modes: the folder tree, the list of names, the footer, and
// the panels of the mode that shows the chain as panels (Classic). A mode
// supplies the markup and the look; this file binds the controls to the engine.
//
// Markup contract:
//   <fieldset data-panel="replace">          one panel
//   <input data-field="replace.find">        one control; "<panel>.on" is the panel's switch
//   <input data-choices="date-formats">      a text field with a list to pick from
//   <input data-tokens="yes">                a text that reads {tokens}; set here for the
//                                            panels, by an editor for its own fields.
//                                            /tokens.js completes them in such a field
//   <th data-sort="name">                    a column the list can be ordered by
//   #path #up #browse #mode #transfer        path bar
//   #assist                                  opens AI assist (/assist.js), where the page loads it
//   #tree #list #files                       folders and items
//   #splitter                                between the two
//   #rename #undo #reset-all                 actions
//   #chain and #counts                       footer
//
// The page never renames, validates or builds names itself: it sends the
// state of its controls and shows what the engine answers. The selection
// lives in the shell too, like the chain, so every mode shows the same one.
//
// A mode with controls of its own (Recipe) uses the rest of this file, the
// list, the selection, the tree and the menus, and passes an editor for
// the rules:
//   start({ edited, select, layout, chain, load, glimpse })
//                                       once; edited() is to be called after a change,
//                                       chain() is the whole chain, load(chain) takes one,
//                                       glimpse(what) shows names that are only tried
//   show(chain)                         the chain to show, as in a config file
//   chain()                             the chain as its controls have it
//   mark(preview)                       the engine's answer: problems, what each step did
//   empty()                             there is nothing to reset

const panelsUI = (() => {
  const { MAC, el, api, t, plural, label, cased } = shell;
  const $ = (id) => document.getElementById(id);

  let opts = {};          // { editor: see above }
  let defaults;           // the state of untouched panels
  let preview;            // the engine's last answer
  let imported = false;   // the chain cannot be shown by the panels: list it read-only
  let sort = "";          // the chain's order_by
  let cursor = null;      // the id of the row the keyboard is on
  let anchor = null;      // the id of the row a range starts from
  let scan = 0;           // the reading of the folder the ids belong to
  let menus = false;      // the shell shows the system's context menus
  let armed = true;       // false right after a rename, until a rule is edited
  let notice = null;      // { text, undo, bad } shown in the footer
  // What steps that are only tried would do: { names: Map(id → { to, problem }), text, bad }.
  // With `held` it stays until the editor takes it away, and Rename waits; `status` is what
  // its rows say, and `back` a link beside the text: { text, run }.
  let glimpsed = null;
  let requests = 0;       // to drop answers that arrive out of order
  let tokenFields = {};   // the controls whose text reads {tokens}: "" or the switch that must be on
  let timer;              // an edit waits here a moment before it is sent; null when none does
  let shownFolder;        // the folder the path bar was last given

  // ------------------------------------------------------- controls ⇄ state --

  const controls = () => [...document.querySelectorAll("[data-field]")];
  // A number field holds a whole number the engine can read: "1e3" is 1000, and
  // twenty digits are cut down, where the engine would refuse the whole request.
  const whole = (text) => Math.max(-999999999, Math.min(999999999, Math.trunc(Number(text)) || 0));
  // A number field left empty means the number the panel starts with, not 0.
  const number = (c) => (c.value.trim() === "" ? valueIn(defaults, c.dataset.field) ?? 0 : whole(c.value));
  const read = (c) => (c.type === "checkbox" ? c.checked : c.type === "number" ? number(c) : c.value);
  const write = (c, v) => { if (c.type === "checkbox") c.checked = !!v; else c.value = v ?? ""; };
  const valueIn = (state, field) => field.split(".").reduce((o, key) => o?.[key], state);

  function readState() {
    const state = structuredClone(defaults);
    state.sort = sort;
    for (const c of controls()) {
      const [panel, key] = c.dataset.field.split(".");
      state[panel][key] = read(c);
    }
    return state;
  }

  function writeState(state) {
    for (const c of controls()) write(c, valueIn(state, c.dataset.field));
    sort = state.sort || "";
  }

  const panels = () => [...document.querySelectorAll("fieldset[data-panel]")].map((fs) => {
    const id = fs.dataset.panel;
    const all = [...fs.querySelectorAll("[data-field]")];
    const toggle = all.find((c) => c.dataset.field === `${id}.on`);
    return { fs, id, toggle, controls: all.filter((c) => c !== toggle), reset: fs.querySelector("button.reset") };
  });

  const isDefault = (c) => read(c) === valueIn(defaults, c.dataset.field);
  const isModified = (p) => p.controls.some((c) => !isDefault(c));

  // ------------------------------------------------------------- the engine --

  const onlyChanges = () => !!$("only-changes")?.checked;

  /** Selected items that an answer found gone from the list, as when a filter hides them: it says how many, once. */
  const dropped = (p) => {
    if (p.dropped) notice = { text: plural(p.dropped,
      { id: "window.footer.dropped.one", defaultMessage: "{n} selected item is no longer in the list.", description: "Singular of the footer message when selected items left the list, as when a filter hides them; {n} is 1." },
      { id: "window.footer.dropped.many", defaultMessage: "{n} selected items are no longer in the list.", description: "Plural of the footer message when selected items left the list, as when a filter hides them; {n} is their number." }) };
  };

  /**
   * Sends a request and shows its answer, unless a newer one was sent since.
   * Requests leave one at a time, in the order they were made. A body can be
   * a function: it is called when its turn comes, and sends nothing if it
   * returns nothing.
   */
  let queue = Promise.resolve();
  function ask(path, body, pick = (reply) => reply, always = false) {
    const mine = ++requests;
    const run = async () => {
      const sent = typeof body === "function" ? body() : body;
      if (!sent) return null;
      // A request that gets no answer at all is shown too, not left as old names.
      const reply = await api(path, sent).catch(() => ({ failed: true, error: t({ id: "window.footer.no_answer", defaultMessage: "The request got no answer. Try again.", description: "Footer error when the window gets no answer at all from the app." }) }));
      // always: the answer says what was done to the files, so it is never dropped.
      if (mine !== requests && !always) return null;
      const folder = preview?.folder;
      if (reply.failed) {
        notice = { text: reply.error || t({ id: "window.footer.failed", defaultMessage: "That did not work.", description: "Footer error when something the user asked for fails and no reason is known." }), bad: true };
        // The list may be older than what the engine has: ask for it again,
        // or every Rename after this one would be refused as out of date.
        const fresh = await api("preview", { only_changes: onlyChanges() }).catch(() => null);
        if (fresh && !fresh.failed) preview = fresh;
      } else {
        preview = pick(reply);
        dropped(preview);
      }
      armed = !preview.spent; // the session knows whether these rules were just used: every mode asks it
      render();
      // The answer to opening a folder may have been dropped for a newer request:
      // whichever answer brings the folder, the tree marks it.
      if (preview.folder !== folder) showInTree();
      return reply;
    };
    return (queue = queue.then(run, run));
  }

  /** The panels changed: send them, get the new names back. */
  function push() {
    if (opts.editor) return ask("chain", { chain: wholeChain(), only_changes: onlyChanges() });
    if (imported) return ask("preview", { only_changes: onlyChanges() });
    return ask("panels", { state: readState(), only_changes: onlyChanges() });
  }

  /** The editor's chain with what this file adds to it: the order of the list. */
  function wholeChain() {
    const chain = opts.editor.chain();
    if (sort) chain.order_by = sort; else delete chain.order_by;
    return chain;
  }

  /**
   * The editor tries steps without taking them: the list shows the names
   * they would give, and the footer what it says, until glimpse(null) or
   * the engine's next answer. One that is held stays through the answers.
   */
  function glimpse(what) {
    if (!what && !glimpsed) return;
    glimpsed = what ? { ...what, scan: preview?.scan, names: new Map(what.names.map((name) => [name.id, name])) } : null;
    if (!preview) return;
    renderList();
    renderFooter();
  }

  /** The editor took a whole chain, a saved one for instance: it is shown and sent. */
  function load(chain) {
    sort = chain.order_by || "";
    opts.editor.show(chain);
    edited();
  }

  function edited() {
    armed = true;
    notice = null;
    clearTimeout(timer);
    timer = setTimeout(() => { timer = null; push(); }, 120);
    decorate(); // the panel reacts at once; the list follows
  }

  /** typed: a person wrote the path, so the session spells it as the disk does. */
  async function openFolder(path, typed = false) {
    if (!path) return;
    notice = null;
    await ask("open", { path, typed });
    showInTree();
  }

  // -------------------------------------------------------------- selection --
  // Only the selected items are renamed. A click marks the rows at once and
  // tells the shell; its answer brings the new names.

  let waiting = []; // changes of the selection that have not left yet

  const rowIndex = (id) => preview.items.findIndex((item) => item.id === id);

  /** op is set, add, remove, all or none; ids are the rows it is about. */
  function select(op, ids = []) {
    armed = true;
    notice = null;
    // A change that replaces the selection makes the ones before it pointless.
    if (op !== "add" && op !== "remove") {
      waiting.forEach((w) => { w.dropped = true; });
      waiting = [];
    }
    const picked = new Set(ids);
    const rows = $("files").rows;
    preview.items.forEach((item, i) => {
      item.selected = op === "all" || (op === "add" ? item.selected || picked.has(item.id)
        : op === "remove" ? item.selected && !picked.has(item.id)
        : picked.has(item.id));
      rows[i]?.classList.toggle("sel", item.selected);
    });
    const change = { op, ids, scan: preview.scan };
    waiting.push(change);
    return ask("select", () => {
      waiting = waiting.filter((w) => w !== change);
      return change.dropped ? null : { op, ids, scan: change.scan, only_changes: onlyChanges() };
    });
  }

  /** The ids of the rows from one row to another, both included. */
  function range(from, to) {
    let a = rowIndex(from), b = rowIndex(to);
    if (a > b) [a, b] = [b, a];
    return preview.items.slice(Math.max(0, a), b + 1).map((item) => item.id);
  }

  const hasAnchor = () => anchor != null && rowIndex(anchor) >= 0;

  /** A click: alone it picks the row, with ⌘/Ctrl it adds or removes it, with Shift it picks a range. */
  function clickRow(id, e) {
    const mod = MAC ? e.metaKey : e.ctrlKey;
    cursor = id;
    if (e.shiftKey && hasAnchor()) return select(mod ? "add" : "set", range(anchor, id));
    anchor = id;
    if (mod) return select(preview.items[rowIndex(id)].selected ? "remove" : "add", [id]);
    return select("set", [id]);
  }

  function selectNone() {
    cursor = anchor = null;
    if (preview.selected || preview.items.some((item) => item.selected)) select("none");
  }

  function initSelection() {
    const list = $("list");
    list.addEventListener("mousedown", (e) => {
      // Ctrl+click is a right click on a Mac: the menu takes it.
      if (e.button !== 0 || (MAC && e.ctrlKey) || e.target.closest("thead")) return;
      // Shift would stretch a text selection made elsewhere up to here.
      if (e.shiftKey) { e.preventDefault(); list.focus(); }
      const row = e.target.closest("tr[data-id]");
      if (row) {
        const id = Number(row.dataset.id);
        // The second press of a double click opens a folder. Not "dblclick": the first press
        // selects, the list is drawn again while the button is down, and the web view sends
        // no click, so no double click either, for a row that was replaced under the pointer.
        const item = e.detail === 2 && !e.shiftKey && !e.metaKey && !e.ctrlKey ? preview.items[rowIndex(id)] : null;
        if (item?.is_dir) openFolder(`${preview.folder}/${item.dir ? `${item.dir}/` : ""}${item.from}`);
        else clickRow(id, e);
      } else if (e.target !== list || (e.offsetX < list.clientWidth && e.offsetY < list.clientHeight)) selectNone(); // not on a scrollbar
    });
    // The arrow keys walk the list, with Shift they stretch the selection.
    list.addEventListener("keydown", (e) => {
      if (e.key === "Escape") { selectNone(); return; }
      const items = preview.items, last = items.length - 1;
      const at = cursor == null ? -1 : rowIndex(cursor);
      const to = { ArrowDown: at + 1, ArrowUp: at < 0 ? last : at - 1, Home: 0, End: last }[e.key];
      if (to === undefined || last < 0 || e.metaKey || e.ctrlKey || e.altKey) return;
      e.preventDefault();
      const index = Math.min(last, Math.max(0, to));
      cursor = items[index].id;
      if (e.shiftKey && hasAnchor()) select("set", range(anchor, cursor));
      else { anchor = cursor; select("set", [cursor]); }
      $("files").rows[index].scrollIntoView({ block: "nearest" });
    });
  }

  let working = false; // a rename or an undo is on its way: a second one waits its turn out

  /**
   * Sends an edit that is still waiting for its moment, and waits for the
   * answers that are on their way: the engine has the rules on show, and the
   * page the names they give. An edit that has left stays without an answer
   * for as long as the folder takes to read.
   */
  async function settle() {
    if (timer) {
      clearTimeout(timer);
      timer = null;
      push();
    }
    await queue.catch(() => {});
  }

  async function rename() {
    if (working || document.querySelector("dialog[open]")) return;
    working = true;
    try {
      await settle();
      if ($("rename").disabled) return;
      // A list that is not whole asks first, and so do rules that write into the files: see confirmIncomplete and confirmUpdate in /shell.js.
      const incomplete = preview.incomplete;
      if (incomplete && !(await shell.confirmIncomplete(incomplete, $("rename").textContent))) return;
      if (preview.updates && !(await shell.confirmUpdate(preview.updates))) return;
      const done = await ask("rename", { revision: preview.revision, only_changes: onlyChanges(), incomplete: !!incomplete }, (r) => r.preview, true);
      if (!done || done.failed) return;
      report(done.report, (n, updated) => (!updated ? plural(n,
        { id: "window.footer.renamed.one", defaultMessage: "Renamed {n} item.", description: "Singular of the footer message after a rename, followed by an Undo link; {n} is the number of items renamed, here 1." },
        { id: "window.footer.renamed.many", defaultMessage: "Renamed {n} items.", description: "Plural of the footer message after a rename, followed by an Undo link; {n} is the number of items renamed." })
        : !n ? plural(updated,
          { id: "window.footer.updated.one", defaultMessage: "Updated {n} file.", description: "Singular of the footer message after the rules wrote into files and renamed none, followed by an Undo link; {n} is the number of files written into, here 1." },
          { id: "window.footer.updated.many", defaultMessage: "Updated {n} files.", description: "Plural of the footer message after the rules wrote into files and renamed none, followed by an Undo link; {n} is the number of files written into." })
        : t({ id: "window.footer.renamed_updated", defaultMessage: "Renamed {renamed}, updated {updated}.", description: "Footer message after the rules renamed items and wrote into files, followed by an Undo link; {renamed} is the number of items renamed, {updated} the number of files written into." }, { renamed: n, updated })), true);
      if (done.unrestored?.length) shell.unrestored(done.unrestored); // a run that failed puts back what it wrote: these it could not
      if (preview.items.some((item) => item.is_dir)) refreshTree(); // a folder may have another name now
    } finally {
      working = false;
    }
  }

  async function undo() {
    if (working || document.querySelector("dialog[open]") || $("undo").disabled) return;
    working = true;
    try {
      const done = await ask("undo", { only_changes: onlyChanges() }, (r) => r.preview, true);
      if (!done || done.failed) return;
      report(done.report, (n, updated) => (updated
        ? t({ id: "window.footer.undone.updated", defaultMessage: "Undone. The files are as they were.", description: "Footer message after Undo Rename took back a run that wrote into files: their content and their names are what they were before it." })
        : t({ id: "window.footer.undone", defaultMessage: "Rename undone. The old names are back.", description: "Footer message after Undo Rename worked; Rename is a noun here." })), false);
      // Files that would not come out as they were are left alone and named: see unrestored in /shell.js.
      if (done.unrestored?.length) shell.unrestored(done.unrestored);
      if (preview.items.some((item) => item.is_dir)) refreshTree();
    } finally {
      working = false;
    }
  }

  /**
   * The folder changes outside the app too: a file is saved, made, renamed
   * or deleted elsewhere. Every little while, and at once when the window
   * comes to the front, the engine is asked whether the folder still reads
   * as the list shows it; the list is read again when it does not, and the
   * tree when a folder came or went. A folder that is slow to read is asked
   * less often, and none is while the window is out of sight: the disk is
   * left alone until the window comes back. A window that gets the keyboard
   * is on show, whatever the web view says of the page.
   */
  let watching, asking = false;
  async function watch(event) {
    if (asking) return;
    asking = true;
    clearTimeout(watching);
    let wait = 2000;
    try {
      if (preview && !working && (!document.hidden || event?.type === "focus")) {
        const began = performance.now();
        const seen = await api("changed").catch(() => null);
        wait = Math.max(wait, 10 * (performance.now() - began));
        if (seen?.changed && !working) {
          if (seen.folders) refreshTree();
          // The next question waits for this answer. The request can wait its turn for long,
          // behind a dialog that is open: asked meanwhile, the folder would be read once for
          // each question.
          await ask("preview", { changed: true, only_changes: onlyChanges() });
        }
      }
    } finally {
      asking = false;
      watching = setTimeout(watch, wait);
    }
  }

  function report(result, text, offerUndo) {
    const problems = result.problems || [];
    if (problems.length) {
      const rolled = result.rolled_back ? ` ${t({ id: "window.footer.rolled_back", defaultMessage: "Nothing was changed.", description: "Sentence added after an error in the footer when a rename failed and every name is as it was before." })}` : "";
      notice = { text: `${problems[0].message}${rolled}`, bad: true };
    } else {
      notice = { text: text(result.renamed, result.updated || 0), undo: offerUndo };
      armed = !offerUndo; // after a rename the rules stay set; renaming again needs an edit first
    }
    render();
  }

  async function resetAll() {
    notice = null;
    armed = true;
    clearTimeout(timer); // an edit that has not left yet is reset with the rest
    timer = null;
    if (imported || opts.editor) {
      requests++; // answers on their way are about the rules from before
      await queue.catch(() => {});
      applyState(await api("reset", {}));
      return;
    }
    writeState({ ...defaults, sort: "" });
    push();
  }

  function applyState(state) {
    notice = null;
    armed = !state.preview.spent;
    defaults = state.defaults;
    imported = !opts.editor && !state.panels_ok;
    document.body.classList.toggle("imported", imported);
    if (opts.editor) {
      opts.editor.show(state.chain);
      sort = state.chain.order_by || "";
    } else {
      writeState(imported ? defaults : state.panels);
      sort = state.panels.sort || "";
    }
    preview = state.preview;
    dropped(preview);
    render();
    showInTree();
  }

  // ----------------------------------------------------------------- render --

  /**
   * The two names of an item as the engine marked them, when the marks are
   * made by rule (View → Highlight Changes): what each rule kept, removed,
   * added, wrote another way and moved. See core/trace.go. `source` is the
   * item, or the name that is only tried; `steps` are the steps the marks
   * count, where a mark can say which one made it.
   *
   * Null where there are no marks, or where they spell other names than
   * the two on show: the names are compared then, see compared.
   */
  function marked(from, to, source, steps) {
    const old = source.from_marks, now = source.to_marks;
    if (!old || !now) return null;
    const spells = (marks, name) => marks.map((m) => m.text).join("") === name.normalize("NFC");
    if (!spells(old, from) || !spells(now, to)) return null;
    const tags = { removed: "del", added: "ins", changed: "mark", moved: "mark.moved" };
    const says = {
      removed: (step) => t({ id: "window.mark.removed", defaultMessage: "Removed by: {step}", description: "Tooltip of the marked characters of an old name in the list that a rule removed; {step} is that rule in a few words, such as: remove “IMG_”." }, { step }),
      added: (step) => t({ id: "window.mark.added", defaultMessage: "Added by: {step}", description: "Tooltip of the marked characters of a new name in the list that a rule added; {step} is that rule in a few words, such as: add prefix “new_”." }, { step }),
      changed: (step) => t({ id: "window.mark.changed", defaultMessage: "Changed by: {step}", description: "Tooltip of the marked characters of a name in the list that a rule wrote another way, as in another case; {step} is that rule in a few words." }, { step }),
      moved: (step) => t({ id: "window.mark.moved", defaultMessage: "Moved by: {step}", description: "Tooltip of the marked characters of a name in the list that a rule put in another place of it; {step} is that rule in a few words." }, { step }),
    };
    const part = (m) => [m.text, tags[m.kind] || "", m.kind && steps?.[m.step] ? says[m.kind](steps[m.step].label) : ""];
    return { old: old.map(part), now: now.map(part) };
  }

  /** The two names of an item, marked by comparing them: what goes and what arrives. */
  function compared(from, to) {
    const parts = diff(from, to);
    return {
      old: parts.filter(([, kind]) => kind !== "+").map(([text, kind]) => [text, kind === "-" ? "del" : ""]),
      now: parts.filter(([, kind]) => kind !== "-").map(([text, kind]) => [text, kind === "+" ? "ins" : ""]),
    };
  }

  /**
   * What changes between two names: [[text, kind]] with kind "=" (in both),
   * "-" (only in the old name) or "+" (only in the new one).
   *
   * Two names often share letters by chance: the 4 of a date is not the 4
   * of a new number. So only this counts as kept:
   * - an extension that both have;
   * - with one piece added or removed and nothing else, all the rest;
   * - otherwise a shared start or end, up to where a word starts in both;
   * - between those, when the two middles are alike (half their letters in
   *   the same order), those letters; if not, the longest run of whole
   *   words that both have, and so on to its left and its right.
   * Even then, a letter or three between much larger changes is taken for
   * chance. The rest of the old name is gone, the rest of the new one new.
   */
  function diff(a, b) {
    const dot = (name) => { const at = name.lastIndexOf("."); return at > 0 ? at : name.length; };
    const ext = a.slice(dot(a));
    const parts = ext && ext === b.slice(dot(b))
      ? [...diffStems(Array.from(a.slice(0, dot(a))), Array.from(b.slice(0, dot(b)))), [ext, "="]]
      : diffStems(Array.from(a), Array.from(b));
    const out = [];
    for (const [text, kind] of parts) {
      const last = out[out.length - 1];
      if (!text) continue;
      if (last && last[1] === kind) last[0] += text; else out.push([text, kind]);
    }
    return out;
  }

  /** Letters and digits make words; any other character is a word of its own. */
  const charKind = (ch) => /[\p{L}\p{M}]/u.test(ch) ? "letter" : /\p{N}/u.test(ch) ? "digit" : "other";
  const wordEdge = (chars, at) => at <= 0 || at >= chars.length ||
    charKind(chars[at]) === "other" || charKind(chars[at - 1]) !== charKind(chars[at]);

  function diffStems(x, y) {
    const least = Math.min(x.length, y.length);
    let head = 0, tail = 0;
    while (head < least && x[head] === y[head]) head++;
    while (tail < least - head && x[x.length - 1 - tail] === y[y.length - 1 - tail]) tail++;
    if (head + tail < least) {
      // Both lost and gained something, so the start and the end may match by chance.
      while (head > 0 && !(wordEdge(x, head) && wordEdge(y, head))) head--;
      while (tail > 0 && !(wordEdge(x, x.length - tail) && wordEdge(y, y.length - tail))) tail--;
    }
    return [
      [x.slice(0, head).join(""), "="],
      ...diffMiddles(x.slice(head, x.length - tail), y.slice(head, y.length - tail)),
      [x.slice(x.length - tail).join(""), "="],
    ];
  }

  /**
   * Whether a run that both names have is there by chance: a letter or
   * three, with changes on each side at least as long and, on one side,
   * twice as long.
   */
  const byChance = (size, before, after) => size <= 3 && size <= Math.min(before, after) && size * 2 <= Math.max(before, after);

  function diffMiddles(x, y) {
    const text = (chars) => chars.join("");
    if (!x.length || !y.length) return [[text(x), "-"], [text(y), "+"]];

    // The most letters that both have, in the same order.
    const n = x.length, m = y.length;
    const lcs = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        lcs[i][j] = x[i] === y[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
      }
    }
    if (lcs[0][0] * 2 < Math.max(n, m)) {
      // Not alike. Whole words that both have still count: the year kept from a date.
      let best = null;
      for (let i = 0; i < n; i++) {
        for (let j = 0; j < m; j++) {
          if (!wordEdge(x, i) || !wordEdge(y, j)) continue;
          let size = 0;
          while (i + size < n && j + size < m && x[i + size] === y[j + size]) size++;
          while (size > 0 && !(wordEdge(x, i + size) && wordEdge(y, j + size))) size--;
          if (size > (best ? best.size : 0)) best = { i, j, size };
        }
      }
      if (!best || byChance(best.size, Math.max(best.i, best.j), Math.max(n - best.i - best.size, m - best.j - best.size))) {
        return [[text(x), "-"], [text(y), "+"]];
      }
      return [
        ...diffMiddles(x.slice(0, best.i), y.slice(0, best.j)),
        [text(x.slice(best.i, best.i + best.size)), "="],
        ...diffMiddles(x.slice(best.i + best.size), y.slice(best.j + best.size)),
      ];
    }

    // As runs: { same } or { gone, come }, one after the other.
    const runs = [];
    const add = (ch, kind) => {
      let last = runs[runs.length - 1];
      if (kind === "=") {
        if (last && last.same !== undefined) last.same += ch; else runs.push({ same: ch });
        return;
      }
      if (!last || last.same !== undefined) runs.push(last = { gone: "", come: "" });
      if (kind === "-") last.gone += ch; else last.come += ch;
    };
    for (let i = 0, j = 0; i < n || j < m;) {
      if (i < n && j < m && x[i] === y[j]) { add(x[i], "="); i++; j++; }
      else if (i < n && (j === m || lcs[i + 1][j] >= lcs[i][j + 1])) { add(x[i], "-"); i++; }
      else { add(y[j], "+"); j++; }
    }

    // What is there by chance joins the changes around it.
    const count = (s) => Array.from(s).length;
    const changes = (run) => (run && run.same === undefined ? Math.max(count(run.gone), count(run.come)) : 0);
    for (let k = 1; k < runs.length - 1; k++) {
      if (runs[k].same === undefined || !byChance(count(runs[k].same), changes(runs[k - 1]), changes(runs[k + 1]))) continue;
      runs.splice(k - 1, 3, {
        gone: runs[k - 1].gone + runs[k].same + runs[k + 1].gone,
        come: runs[k - 1].come + runs[k].same + runs[k + 1].come,
      });
      k = 0; // the larger change may now swallow a run before it
    }
    return runs.flatMap((run) => (run.same !== undefined ? [[run.same, "="]] : [[run.gone, "-"], [run.come, "+"]]));
  }

  /**
   * A name as two spans: the head gives way with an ellipsis, the tail (the
   * last characters, extension included) always shows. `parts` is
   * [[text, tag, title]]. A tag wraps that text in the element of its name,
   * with the class after a dot if it has one: "ins" for what arrives, "del"
   * for what goes, "mark" for what is written another way and "mark.moved"
   * for what is in another place. A title says more under the pointer.
   */
  const TAIL = 9, TAIL_MAX = 26;
  function nameNode(parts) {
    const chars = parts.flatMap(([text, tag, title]) => Array.from(text, (ch) => [ch, tag, title]));
    const lastMark = chars.findLastIndex(([, tag]) => tag);
    const reach = lastMark < 0 ? 0 : chars.length - lastMark + 2;
    const tail = reach > TAIL && reach <= TAIL_MAX ? reach : TAIL;
    const cut = chars.length > tail + 6 ? chars.length - tail : chars.length;
    const fill = (span, slice) => {
      let run = null, runTag, runTitle;
      for (const [ch, tag, title] of slice) {
        if (!run || tag !== runTag || title !== runTitle) {
          run = tag ? el(...tag.split(".")) : document.createTextNode("");
          if (tag && title) run.title = title;
          runTag = tag; runTitle = title;
          span.append(run);
        }
        run.textContent += ch;
      }
      return span;
    };
    const node = el("span", "fname");
    node.title = chars.map(([ch]) => ch).join("");
    node.append(fill(el("span", "head"), chars.slice(0, cut)), fill(el("span", "tail"), chars.slice(cut)));
    return node;
  }

  function size(bytes, isDir) {
    if (isDir) return "";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let n = bytes, u = 0;
    while (n >= 1024 && u < units.length - 1) { n /= 1024; u++; }
    return `${u ? n.toFixed(2) : n} ${units[u]}`;
  }

  /** What is wrong with an item's new name, in two words. */
  function problemLabel(code) {
    if (code === "name.duplicate") return t({ id: "window.status.duplicate", defaultMessage: "Duplicate", description: "Status after a ⚠︎ sign in the Status column: another item would get the same new name (a duplicate, not the verb)." });
    if (code === "name.exists") return t({ id: "window.status.exists", defaultMessage: "Name taken", description: "Status after a ⚠︎ sign in the Status column: another file already has the new name." });
    if (code === "action.failed") return t({ id: "window.status.failed", defaultMessage: "Rule failed", description: "Status after a ⚠︎ sign in the Status column: a rule could not be applied to this item's name." });
    return t({ id: "window.status.invalid", defaultMessage: "Invalid name", description: "Status after a ⚠︎ sign in the Status column: the new name is not one a file can have." });
  }

  /**
   * Marks the controls whose text reads {tokens}: /tokens.js completes them
   * there. The engine says which they are, and Match is one only while
   * Simple is on: see TokenControls in panels/panels.go.
   */
  function markTokenFields() {
    for (const [name, when] of Object.entries(tokenFields)) {
      const input = document.querySelector(`[data-field="${name}"]`);
      if (!input) continue;
      if (!when || document.querySelector(`[data-field="${when}"]`)?.checked) input.dataset.tokens = "yes";
      else delete input.dataset.tokens;
    }
  }

  /** Panels: which are in use, which are off, which control the engine refused. */
  function decorate() {
    markTokenFields();
    const inUse = new Set((preview?.steps || []).filter((s) => s.enabled).map((s) => s.panel));
    let anyModified = false;
    for (const p of panels()) {
      const modified = isModified(p);
      const on = !p.toggle || p.toggle.checked;
      anyModified ||= modified || !on;
      p.fs.classList.toggle("active", on && (inUse.has(p.id) || (p.id === "filters" && modified)));
      p.fs.disabled = !on;
      if (p.reset) p.reset.hidden = !modified;
      p.controls.forEach((c) => c.classList.toggle("is-default", isDefault(c)));
    }
    $("reset-all").disabled = opts.editor ? opts.editor.empty() : !anyModified && !imported;

    document.querySelectorAll(".invalid").forEach((n) => {
      n.classList.remove("invalid");
      n.title = n.dataset.title || "";
    });
    for (const problem of preview?.problems || []) {
      if (!problem.field || problem.severity !== "error") continue;
      const node = document.querySelector(`[data-field="${problem.field}"]`) || document.querySelector(`fieldset[data-panel="${problem.field}"]`);
      if (!node) continue;
      if (!node.classList.contains("invalid")) node.dataset.title = node.title;
      node.classList.add("invalid");
      node.title = problem.message;
    }
    if (preview) opts.editor?.mark(preview);
  }

  /** The system's icon for a kind of item: a folder, or a file by its extension. */
  function icon(isDir, name = "") {
    const img = el("img", "icon");
    img.alt = "";
    img.draggable = false;
    const dot = name.lastIndexOf(".");
    img.src = isDir ? "/api/icon?kind=folder" : `/api/icon?ext=${encodeURIComponent(dot > 0 ? name.slice(dot + 1).toLowerCase() : "")}`;
    return img;
  }

  function renderList() {
    const body = $("files");
    body.replaceChildren();
    const rows = preview.items;
    if (preview.scan !== scan) {
      // Another reading of the folder: the ids name other rows now.
      scan = preview.scan;
      cursor = anchor = rows.find((item) => item.selected)?.id ?? null;
    }
    rows.forEach((item) => {
      const tried = glimpsed?.names.get(item.id); // the name that steps which are only tried would give
      const to = tried ? tried.to : item.to;
      const changed = item.from !== to;
      const bad = tried ? !!tried.problem : item.severity === "error";
      const tags = tried ? [] : item.tags || []; // what the rules write into the file
      const tr = el("tr", [item.selected ? "sel" : "", bad ? "conflict" : "", tags.length ? "has-tags" : "", tried ? "tried" : item.severity ? `problem-${item.severity}` : ""].filter(Boolean).join(" "));
      tr.dataset.id = item.id;
      tr.setAttribute("aria-selected", item.selected);
      const oldCell = el("td"), newCell = el("td", changed ? "changed" : "same"), status = el("td");
      const cell = el("div", "cell");
      cell.append(icon(item.is_dir, item.from));
      if (item.dir) cell.append(el("span", "dir", `${item.dir}/`));
      // The marks of the rules where the engine sent them, and the two names compared where not.
      // A name that is only tried counts the steps of its own chain: its marks do not say which.
      const names = !changed ? { old: [[item.from, ""]], now: [[to, ""]] }
        : marked(item.from, to, tried || item, tried ? null : preview.steps) || compared(item.from, to);
      cell.append(nameNode(names.old));
      const inner = el("div", "cell");
      inner.append(nameNode(names.now));
      newCell.append(inner);
      if (tags.length) {
        // Under the new name, each tag with the value it holds and the one it gets.
        const none = t({ id: "window.tags.none", defaultMessage: "empty", description: "Shown in the list in place of the value of a tag that holds nothing, or that a rule empties, as in Title: empty → My Song." });
        const lines = el("div", "tags");
        for (const tag of tags) {
          const line = el("div");
          line.append(el("span", "tag-name", `${shell.tagName(tag.field)}: `), tag.from ? el("del", "", tag.from) : el("i", "", none),
            " → ", tag.to ? el("ins", "", tag.to) : el("i", "", none));
          line.title = line.textContent;
          lines.append(line);
        }
        newCell.append(lines);
      }
      oldCell.append(cell);
      if (tried) {
        status.className = bad ? "st-conflict" : "st-rename";
        status.textContent = bad
          ? t({ id: "window.status.tried.bad", defaultMessage: "⚠︎ Would not work", description: "Status in the Status column while rules are only tried out: the item's new name would have a problem." })
          : glimpsed.status || (changed
            ? t({ id: "window.status.tried.rename", defaultMessage: "→ Would rename", description: "Status in the Status column while rules are only tried out: these rules would give the item a new name." })
            : t({ id: "window.status.tried.same", defaultMessage: "Would not change", description: "Status in the Status column while rules are only tried out: these rules would leave the item's name as it is." }));
        status.title = tried.problem || "";
      } else if (bad) {
        status.className = "st-conflict";
        status.textContent = `⚠︎ ${problemLabel(item.code)}`;
        status.title = item.problem;
      } else if (tags.length) {
        status.className = "st-rename";
        status.textContent = (changed
          ? t({ id: "window.status.rename_update", defaultMessage: "→ Rename, update", description: "Status in the Status column of a file that the rules give a new name and write into, as when they write the tags of a song (two verbs)." })
          : t({ id: "window.status.update", defaultMessage: "→ Update", description: "Status in the Status column of a file that the rules write into and do not rename, as when they write the tags of a song (verb)." }))
          + (item.problem ? " ⚠︎" : "");
        status.title = item.problem || "";
      } else if (changed) {
        status.className = "st-rename";
        status.textContent = item.problem
          ? t({ id: "window.status.rename.warned", defaultMessage: "→ Rename ⚠︎", description: "Status in the Status column of an item that gets a new name with a warning, which its tooltip explains." })
          : t({ id: "window.status.rename", defaultMessage: "→ Rename", description: "Status in the Status column of an item that the rules give a new name: Rename will change it (verb)." });
        status.title = item.problem || "";
      }
      tr.append(oldCell, newCell, el("td", "num", size(item.size, item.is_dir)), el("td", "", item.modified), el("td", "", item.created), status);
      body.append(tr);
    });
    if (!rows.length) {
      const text = !preview.total ? t({ id: "window.list.empty", defaultMessage: "Nothing to rename in this folder.", description: "Text in the empty list when the folder on show has no item to list." })
        : opts.editor ? t({ id: "window.list.unchanged.steps", defaultMessage: "Nothing changes yet. Add a step and the new names appear here.", description: "Text in the empty list, in a mode whose rules are steps, when only changes are shown and no name changes." })
        : t({ id: "window.list.unchanged.panels", defaultMessage: "Nothing changes yet. Set a rule below and the new names appear here.", description: "Text in the empty list, in Classic mode, when only changes are shown and no name changes; the panels are below the list." });
      const td = el("td", "empty", text);
      td.colSpan = 6;
      const tr = el("tr");
      tr.append(td);
      body.append(tr);
    }
    document.querySelectorAll("th[data-sort]").forEach((th) => {
      const key = th.dataset.sort;
      th.setAttribute("aria-sort", sort === key ? "ascending" : sort === `-${key}` ? "descending" : "none");
      th.title = t({ id: "window.column.sort.tip", defaultMessage: "Order the items by this column. Counters number them in this order.", description: "Tooltip of the column headings Name, Size, Modified and Created; counters are the running numbers that rules add to names." });
    });
  }

  function renderFooter() {
    const errors = preview.problems.filter((p) => p.severity === "error");
    const { changes, conflicts, total, truncated } = preview;
    const updates = preview.updates || 0; // files the rules write into: the button says Update, and asks first
    const touched = preview.touched || changes;
    const picked = preview.selected;
    const all = MAC ? "⌘A" : "Ctrl+A";

    const rename = $("rename");
    rename.disabled = !preview.can_rename || !armed || !!glimpsed?.held;
    $("undo").disabled = !preview.can_undo;
    // A run that wrote into the files is taken back as a whole: what they held and their names.
    $("undo").textContent = preview.undo_updates
      ? label({ id: "window.undo.update", defaultMessage: "Undo Update", description: "Text of the Undo Rename button at the bottom of the window after the rules wrote into the files themselves, as when they wrote the tags of songs: it gives the files back what they held and the names they had before that run. Update is a noun here." })
      : label({ id: "window.undo", defaultMessage: "Undo Rename", description: "Button at the bottom of the window: gives the items back the names they had before the last rename." });
    rename.textContent = updates
      ? cased(plural(touched,
        { id: "window.update.items.one", defaultMessage: "Update {n} Item", description: "Singular of the main button's text, in place of Rename, when the rules write into the files themselves, as when they write the tags of songs; {n} is the number of items written into or renamed, here 1." },
        { id: "window.update.items.many", defaultMessage: "Update {n} Items", description: "Plural of the main button's text, in place of Rename, when the rules write into the files themselves, as when they write the tags of songs; {n} is the number of items written into or renamed." }))
      : changes
      ? cased(plural(changes,
        { id: "window.rename.items.one", defaultMessage: "Rename {n} Item", description: "Singular of the Rename button's text when names would change; {n} is the number of items that get a new name, here 1." },
        { id: "window.rename.items.many", defaultMessage: "Rename {n} Items", description: "Plural of the Rename button's text when names would change; {n} is the number of items that get a new name." }))
      : label({ id: "window.rename", defaultMessage: "Rename", description: "The main button at the bottom of the window: gives the selected items their new names (verb)." });
    rename.title = glimpsed?.held ? t({ id: "window.rename.tip.held", defaultMessage: "The list does not show the final names now. Show them to rename", description: "Tooltip of the Rename button, which is off while the list shows the names as they are after an earlier step." })
      : !picked ? t({ id: "window.rename.tip.unselected", defaultMessage: "Select the items to rename first ({keys} selects them all)", description: "Tooltip of the Rename button while no item is selected; {keys} is the shortcut that selects every item, ⌘A or Ctrl+A." }, { keys: all })
      : errors.length ? t({ id: "window.rename.tip.invalid", defaultMessage: "Fix the rule marked in red first", description: "Tooltip of the Rename button while a rule has an error and its field is marked in red." })
      : conflicts ? plural(conflicts,
        { id: "window.rename.tip.conflicts.one", defaultMessage: "Fix {n} conflict first: see the Status column", description: "Singular of the Rename button's tooltip while new names have problems; {n} is the number of such items, here 1." },
        { id: "window.rename.tip.conflicts.many", defaultMessage: "Fix {n} conflicts first: see the Status column", description: "Plural of the Rename button's tooltip while new names have problems; {n} is the number of such items." })
      : !changes && !updates ? t({ id: "window.rename.tip.unchanged", defaultMessage: "No name would change", description: "Tooltip of the Rename button while the rules change none of the selected names." })
      : !armed ? t({ id: "window.rename.tip.spent", defaultMessage: "Already renamed. Change a rule to rename again", description: "Tooltip of the Rename button right after a rename, while the rules are the ones just used." })
      : updates ? t({ id: "window.update.tip.ready", defaultMessage: "Write into the files and rename them now ({keys}). The files themselves change: keep a backup", description: "Tooltip of the main button when it says Update: the rules write into the files, as when they write the tags of songs; {keys} is its keyboard shortcut, ⌘↩ or Ctrl+Enter; a backup is a copy of the files kept elsewhere." }, { keys: MAC ? "⌘↩" : "Ctrl+Enter" })
      : t({ id: "window.rename.tip.ready", defaultMessage: "Rename the items now ({keys})", description: "Tooltip of the Rename button when it can be used; {keys} is its keyboard shortcut, ⌘↩ or Ctrl+Enter." }, { keys: MAC ? "⌘↩" : "Ctrl+Enter" });
    $("undo").title = preview.undo_updates
      ? t({ id: "window.undo.update.tip", defaultMessage: "Put the files back as they were before the last update ({keys})", description: "Tooltip of the Undo Update button, which Undo Rename becomes after the rules wrote into the files, as when they wrote the tags of songs: it gives the files back what they held and their names; {keys} is its keyboard shortcut, ⌘Z or Ctrl+Z; update is a noun here." }, { keys: MAC ? "⌘Z" : "Ctrl+Z" })
      : t({ id: "window.undo.tip", defaultMessage: "Put back the names from before the last rename ({keys})", description: "Tooltip of the Undo Rename button; {keys} is its keyboard shortcut, ⌘Z or Ctrl+Z; rename is a noun here." }, { keys: MAC ? "⌘Z" : "Ctrl+Z" });
    if (!opts.editor) $("reset-all").title = t({ id: "window.reset_all.tip", defaultMessage: "Clear every rule and switch all panels back on", description: "Tooltip of the Reset All button in Classic mode." });

    // "1 …" is a message of its own where the words after the number change with it in another language.
    const tally = [plural(total,
      { id: "window.counts.items.one", defaultMessage: "{n} item", description: "Singular of the footer's count of the items in the list; {n} is 1." },
      { id: "window.counts.items.many", defaultMessage: "{n} items", description: "Plural of the footer's count of the items in the list; {n} is that number, which can be 0." })];
    if (total) tally.push(picked
      ? plural(picked,
        { id: "window.counts.selected.one", defaultMessage: "1 selected", description: "Singular of the footer's count of selected items, with the number 1 written in the text." },
        { id: "window.counts.selected.many", defaultMessage: "{n} selected", description: "Plural of the footer's count of selected items; {n} is that number, 2 or more." })
      : t({ id: "window.counts.selected.none", defaultMessage: "none selected", description: "Part of the footer's counts when no item is selected: 12 items · none selected." }));
    if (picked && (changes || !updates)) tally.push(changes
      ? t({ id: "window.counts.changes", defaultMessage: "{n} to rename", description: "Part of the footer's counts: {n} is the number of selected items that get a new name, 1 or more." }, { n: changes })
      : t({ id: "window.counts.changes.none", defaultMessage: "nothing to rename", description: "Part of the footer's counts when the rules change no selected name: 12 items · 3 selected · nothing to rename." }));
    if (picked && updates) tally.push(t({ id: "window.counts.updates", defaultMessage: "{n} to update", description: "Part of the footer's counts when the rules write into files, as when they write the tags of songs: {n} is the number of selected files written into, 1 or more." }, { n: updates }));
    if (truncated) tally.push(t({ id: "window.counts.truncated", defaultMessage: "showing the first {n}", description: "Part of the footer's counts when the list is cut short; {n} is the number of items it shows." }, { n: preview.items.length }));

    const chain = $("chain");
    chain.replaceChildren();
    if (glimpsed) {
      chain.append(el("b", glimpsed.bad ? "bad" : "", glimpsed.text));
      if (glimpsed.back) {
        const link = el("button", "link", glimpsed.back.text);
        link.onclick = glimpsed.back.run;
        chain.append(" ", link);
      }
    } else if (notice) {
      chain.append(el("b", notice.bad ? "bad" : "", notice.text));
      if (notice.undo && preview.can_undo) {
        const link = el("button", "link", label({ id: "window.footer.renamed.undo", defaultMessage: "Undo", description: "Link beside the footer message after a rename: gives the items their old names back (verb)." }));
        link.onclick = undo;
        chain.append(" ", link);
      }
    } else if (errors.length) {
      chain.append(el("b", "bad", `⚠︎ ${errors[0].message}`));
    } else if (!picked && total && preview.steps.some((s) => s.enabled)) {
      chain.append(
        el("b", "", t({ id: "window.footer.select", defaultMessage: "Select the items to rename.", description: "Footer message, in bold, while rules are set and no item is selected; the sentence with the select-all shortcut follows it." })),
        ` ${t({ id: "window.footer.select.keys", defaultMessage: "{keys} selects them all.", description: "Sentence after Select the items to rename. in the footer; {keys} is the shortcut, ⌘A or Ctrl+A; them means the items." }, { keys: all })}`);
    } else if (!opts.editor) {
      const steps = preview.steps.filter((s) => s.enabled);
      chain.append(steps.length
        ? `${t({ id: "window.footer.rules", defaultMessage: "Rules, in order:", description: "Start of the footer line in Classic mode, followed by the rules in use: Rules, in order: Replace › Numbering." })} `
        : t({ id: "window.footer.rules.none", defaultMessage: "No rules set. Names stay as they are.", description: "Footer text in Classic mode while no panel has a rule set." }));
      steps.forEach((step, n) => {
        if (n) chain.append(el("span", "sep", "›"));
        const b = el("b", "", step.label);
        b.title = step.command;
        chain.append(b);
      });
    }
    chain.title = chain.textContent;
    const counts = $("counts");
    counts.replaceChildren(tally.join(" · "));
    if (conflicts) counts.append(" · ", el("span", "bad", `⚠︎ ${plural(conflicts,
      { id: "window.counts.conflicts.one", defaultMessage: "{n} conflict", description: "Singular of the footer's count of items whose new name has a problem, shown after a ⚠︎ sign; {n} is 1." },
      { id: "window.counts.conflicts.many", defaultMessage: "{n} conflicts", description: "Plural of the footer's count of items whose new name has a problem, shown after a ⚠︎ sign; {n} is that number." })}`));
  }

  /** The chain as a read-only list, when the panels cannot show it. */
  function renderImported() {
    let box = $("imported");
    if (!imported) { box?.remove(); return; }
    if (!box) {
      box = el("section");
      box.id = "imported";
      document.querySelector(".rules").before(box);
    }
    box.replaceChildren(el("p", "", t({ id: "window.imported.intro", defaultMessage: "These rules were imported and the panels cannot show them. They still run, in this order:", description: "Text in Classic mode above the numbered list of imported rules that the panels have no fields for." })));
    const list = el("ol");
    for (const step of preview.steps) {
      const li = el("li", step.enabled ? "" : "off", step.label);
      li.append(el("code", "", step.command));
      list.append(li);
    }
    const clear = el("button", "", label({ id: "window.imported.clear", defaultMessage: "Clear and Use the Panels", description: "Button under the list of imported rules in Classic mode: removes those rules so that the panels can be used again." }));
    clear.onclick = resetAll;
    box.append(list, clear);
  }

  function render() {
    if (!preview) return;
    // It was about the list as it was. One that is held stays, while its ids still name these rows.
    if (glimpsed && !(glimpsed.held && glimpsed.scan === preview.scan)) glimpsed = null;
    // Not while a path is typed there, unless the folder changed under it.
    if (preview.folder !== shownFolder || document.activeElement !== $("path")) $("path").value = preview.folder;
    shownFolder = preview.folder;
    $("up").disabled = !preview.parent;
    decorate();
    renderImported();
    renderList();
    renderFooter();
  }

  // ------------------------------------------------------------ folder tree --
  // <details>/<summary> gives collapsing for free. A folder's contents are
  // read when it is first opened, one folder at a time. Which folders are
  // open, how far the tree is scrolled and how wide it is are part of the
  // layout the session keeps, so the tree looks the same after a change of
  // mode, and the next time the app starts.

  let openFolders = new Set();
  let treeReady = false;       // false while the tree is put back as it was
  const loads = new WeakMap(); // a folder's node → the reading of its subfolders

  function keepTree() {
    if (!treeReady) return;
    const tree = $("tree");
    const width = parseInt(document.documentElement.style.getPropertyValue("--tree-w"), 10) || 0;
    shell.keep({ tree: { open: [...openFolders], top: Math.round(tree.scrollTop), left: Math.round(tree.scrollLeft), width } });
  }

  /** root is the place the folder hangs under: the same folder can show under two. */
  function folderNode(place, root = place.path) {
    const details = el("details");
    details.dataset.key = `${root}\n${place.path}`;
    details.dataset.root = root;
    const row = el("summary");
    row.dataset.path = place.path;
    row.append(icon(true), el("span", "", place.name));
    row.title = place.path;
    details.append(row);
    details.addEventListener("toggle", () => {
      if (details.open) { openFolders.add(details.dataset.key); loadFolder(details); } else openFolders.delete(details.dataset.key);
      keepTree();
    });
    // The arrow opens and folds. The rest of the row shows the folder's
    // items and opens it, but a click never folds it: that took what was
    // just clicked out of sight. A double click does both: it leaves the
    // folder the other way than it was before its first click, so open
    // becomes folded and folded becomes open. A key (detail 0) does both too.
    let wasOpen = false; // before the first click of a double click
    row.addEventListener("click", (e) => {
      if (e.detail > 0 && e.clientX < row.firstElementChild.getBoundingClientRect().left) return;
      if (e.detail === 1) wasOpen = details.open;
      if (e.detail > 1) {
        // The first click showed the folder's items and left it open: fold it only if it was open before.
        if (e.detail > 2 || !wasOpen) e.preventDefault();
        return;
      }
      if (e.detail > 0 && details.open) e.preventDefault();
      openFolder(place.path);
    });
    return details;
  }

  /** Reads the subfolders of a folder, once, and opens those that were open before. */
  function loadFolder(details) {
    if (!loads.has(details)) {
      loads.set(details, (async () => {
        const hidden = document.querySelector('[data-field="filters.hidden"]')?.checked;
        const path = details.firstElementChild.dataset.path;
        const children = await api(`folders?path=${encodeURIComponent(path)}&hidden=${!!hidden}`);
        details.append(...(Array.isArray(children) ? children : []).map((child) => folderNode(child, details.dataset.root)));
        await reopen(details.children);
      })());
    }
    return loads.get(details);
  }

  const reopen = (nodes) => Promise.all([...nodes].filter((node) => openFolders.has(node.dataset.key)).map((node) => {
    node.open = true;
    return loadFolder(node);
  }));

  /** Builds the tree as kept was: the tree of the layout from the last time. */
  async function renderTree(kept) {
    const tree = $("tree");
    openFolders = new Set(kept.open || []);
    if (kept.width) document.documentElement.style.setProperty("--tree-w", `${kept.width}px`);
    tree.replaceChildren(...(await api("places")).map((place) => folderNode(place)));
    await reopen(tree.children);
    // The way to the current folder may lead through a hidden folder, which
    // no listing has: it is added here, and what was open under it opens again.
    await showInTree(!kept.top);
    // Folders that are gone, or not on show any more, are forgotten.
    openFolders = new Set([...tree.querySelectorAll("details[open]")].map((node) => node.dataset.key));
    if (kept.top || kept.left) tree.scrollTo(kept.left || 0, kept.top || 0);
    treeReady = true;
    tree.addEventListener("scroll", keepTree, { passive: true });
  }

  /** Reads the tree again, with the same folders open: folders were renamed, or Refresh asks for it. */
  function refreshTree() {
    if (!treeReady) return null;
    treeReady = false;
    const tree = $("tree");
    return renderTree({ open: [...openFolders], top: tree.scrollTop, left: tree.scrollLeft });
  }

  // Only on Windows does a backslash part a path: elsewhere it is a character of a name.
  const sepOf = (path) => (shell.WIN && path.includes("\\") ? "\\" : "/");
  const under = (parent) => (parent.endsWith(sepOf(parent)) ? parent : parent + sepOf(parent));
  const inside = (path, parent) => path === parent || path.startsWith(under(parent));

  /** The folder of a node that leads to path. A hidden one is not listed: it is added. */
  function stepTowards(node, path) {
    const parent = node.firstElementChild.dataset.path;
    const folders = [...node.children].filter((child) => child.tagName === "DETAILS");
    const found = folders.find((child) => inside(path, child.firstElementChild.dataset.path));
    if (found) return found;
    const name = path.slice(under(parent).length).split(sepOf(parent))[0];
    if (!name) return null;
    const added = folderNode({ name, path: under(parent) + name }, node.dataset.root);
    const after = folders.find((child) => child.firstElementChild.textContent.toLowerCase() > name.toLowerCase());
    if (after) after.before(added); else node.append(added);
    return added;
  }

  /**
   * Marks the current folder in the tree. If it is not on show, the folders
   * above it are opened, from the nearest one that is.
   */
  let shows = 0;
  async function showInTree(scroll = true) {
    const mine = ++shows;
    const tree = $("tree"), folder = preview?.folder;
    if (!folder || !tree.children.length) return;
    const shown = (row) => {
      for (let up = row.parentElement.parentElement; up !== tree; up = up.parentElement) if (!up.open) return false;
      return true;
    };
    const rows = [...tree.querySelectorAll("summary")].filter(shown);
    let row = rows.find((r) => r.dataset.path === folder);
    if (!row) {
      const above = rows.filter((r) => inside(folder, r.dataset.path)).sort((a, b) => b.dataset.path.length - a.dataset.path.length)[0];
      for (let node = above?.parentElement; node && !row;) {
        node.open = true;
        await loadFolder(node);
        if (mine !== shows) return;
        node = stepTowards(node, folder);
        if (node?.firstElementChild.dataset.path === folder) row = node.firstElementChild;
      }
    }
    tree.querySelector(".sel")?.classList.remove("sel");
    if (!row) return;
    row.classList.add("sel");
    if (scroll) row.scrollIntoView({ block: "nearest", inline: "nearest" });
  }

  function initSplitter() {
    const splitter = $("splitter");
    splitter.addEventListener("pointerdown", (down) => {
      const start = $("tree").getBoundingClientRect().width - down.clientX;
      splitter.setPointerCapture(down.pointerId);
      const up = () => { splitter.onpointermove = null; keepTree(); };
      splitter.onpointermove = (move) => {
        // Let go while another button is down, the left button gives no pointerup:
        // the web view sends a move that names the button. The drag ends there.
        if (move.button === 0) { up(); return; }
        const width = Math.min(520, Math.max(140, start + move.clientX));
        document.documentElement.style.setProperty("--tree-w", `${width}px`);
      };
      splitter.onpointerup = up;
    });
  }

  // The edge between two headings of the list can be dragged: the column on
  // its left takes what the one on its right gives up. The New Name column
  // is never given a width: it takes what the others leave, in every mode
  // and at every size of the window, down to a floor under which the list
  // scrolls sideways. A double click on an edge gives its two columns back
  // the widths of the mode. The widths are part of the layout the session keeps.
  const NARROWEST = 48, FLEX = 1, FLEX_FLOOR = 120;
  function initColumns(kept) {
    const table = document.querySelector(".files table");
    const cols = [...table.querySelectorAll("col")], heads = [...table.tHead.rows[0].cells];
    const width = (i) => heads[i].getBoundingClientRect().width;
    // The columns a mode gives no width share what is left: the names.
    const shares = cols.map((col) => getComputedStyle(col).width === "auto");
    const widths = cols.map((_, i) => (i === FLEX ? 0 : Number(kept?.[i]) || 0));
    const show = () => {
      cols.forEach((col, i) => { col.style.width = widths[i] ? `${widths[i]}px` : ""; });
      const others = heads.reduce((sum, _, i) => sum + (i === FLEX ? 0 : width(i)), 0);
      table.style.minWidth = widths.some(Boolean) ? `${Math.ceil(others) + FLEX_FLOOR}px` : "";
    };
    const save = () => shell.keep({ columns: widths.some(Boolean) ? [...widths] : [] });
    show();
    heads.slice(0, -1).forEach((th, i) => {
      const edge = el("span", "col-edge");
      edge.title = t({ id: "window.column.edge.tip", defaultMessage: "Drag to make this column wider or narrower. Double-click for its own width.", description: "Tooltip of the edge between two column headings of the list; its own width is the width the column starts with." });
      th.append(edge);
      edge.addEventListener("click", (e) => e.stopPropagation()); // not a click on the heading, which sorts
      edge.addEventListener("dblclick", () => { widths[i] = widths[i + 1] = 0; show(); save(); });
      edge.addEventListener("pointerdown", (down) => {
        if (down.button !== 0) return;
        down.preventDefault();
        edge.setPointerCapture(down.pointerId);
        // Beside the New Name column, the edge follows the pointer only if that
        // column alone takes up the change: the other name keeps the width it has.
        if (i === FLEX || i + 1 === FLEX) shares.forEach((share, j) => { if (share && j !== FLEX && !widths[j]) widths[j] = Math.round(width(j)); });
        const both = width(i) + width(i + 1), from = width(i) - down.clientX;
        const move = (e) => {
          // Let go while another button is down, the left button gives no pointerup but a move that names it.
          if (e.button === 0) { up(); return; }
          const left = Math.round(Math.min(both - NARROWEST, Math.max(NARROWEST, from + e.clientX)));
          if (i !== FLEX) widths[i] = left;
          if (i + 1 !== FLEX) widths[i + 1] = Math.round(both) - left;
          show();
        };
        const up = () => {
          edge.removeEventListener("pointermove", move);
          edge.removeEventListener("pointerup", up);
          edge.removeEventListener("pointercancel", up);
          save();
        };
        edge.addEventListener("pointermove", move);
        edge.addEventListener("pointerup", up);
        edge.addEventListener("pointercancel", up);
      });
    });
  }

  // ------------------------------------------------------------------ reads --
  // A text field that reads more than plain text says so at its end: .* for
  // a regular expression, *? for wildcards. See .reads in theme.css.

  /**
   * Puts a text field in the box that shows what it reads: "regex", "wildcards", or "" for plain text. Returns the box.
   * A field for a regular expression gets a button after it, three dots, that opens the pattern editor (/regex.js).
   * about() says what the editor needs of the field when it opens: the part of a name the pattern is tried on
   * ("name", "extension" or "full"), what the rule uses it for and whether it ignores case.
   */
  function reads(input, kind, about) {
    const box = el("span", "reads");
    box.dataset.reads = kind || "";
    input.replaceWith(box);
    box.append(input);
    if (kind === "regex" && typeof regexEditor !== "undefined") {
      const open = el("button");
      open.type = "button";
      open.title = t({ id: "regex.open.tip", defaultMessage: "Pattern editor: try the pattern on the names, pick one from a library, or have AI write it", description: "Tooltip of the small button with three dots after a field that takes a regular expression; it opens the pattern editor dialog." });
      open.setAttribute("aria-label", t({ id: "regex.open", defaultMessage: "Open the pattern editor", description: "Screen-reader name of the small button with three dots after a field that takes a regular expression." }));
      open.addEventListener("click", () => regexEditor.open(input, about?.() || {}, applyState));
      box.classList.add("edits");
      box.append(open);
    }
    return box;
  }

  // ---------------------------------------------------------------- choices --
  // A text field with a list to pick from. The browser's own <datalist> is
  // as narrow as the field and shows only the entries that match what the
  // field holds; this list always shows every entry, is as wide as its
  // longest one, and says what each entry gives. Typing stays free.
  // The page holds one list of a kind, such as the date formats: it shows
  // under the field that asks for it. So a field made later takes it too,
  // as the fields of a step are.

  /** Makes the list of groups. What it returns gives the list to a text field, and returns that field with its button. */
  function choiceList(groups) {
    const list = el("div", "choices");
    list.setAttribute("role", "listbox");
    list.hidden = true;
    const rows = [];
    for (const group of groups) {
      list.append(el("div", "group", group.title));
      for (const choice of group.formats) {
        const row = el("div", "choice");
        row.setAttribute("role", "option");
        row.dataset.value = choice.format;
        row.append(el("span", "value", choice.format), el("span", "eg", choice.example), el("span", "note", choice.note || ""));
        list.append(row);
        rows.push(row);
      }
    }
    document.body.append(list);

    let at = -1;
    let shown = null; // the field the list is open for: { input, box, button }
    const mark = (i, scroll = true) => {
      at = i;
      rows.forEach((row, n) => row.classList.toggle("at", n === i));
      if (scroll) rows[i]?.scrollIntoView({ block: "nearest" });
    };
    const close = () => {
      list.hidden = true;
      shown?.button.setAttribute("aria-expanded", "false");
      shown = null;
    };
    // Below the field if it fits there, else on the side with more room.
    const place = () => {
      const field = shown.box.getBoundingClientRect(), top = list.scrollTop;
      list.style.maxHeight = "none";
      list.style.minWidth = `${field.width}px`;
      const full = list.offsetHeight, below = innerHeight - field.bottom - 8, above = field.top - 8;
      const up = below < full && above > below;
      const height = Math.min(full, up ? above : below);
      list.style.maxHeight = `${height}px`;
      list.style.top = `${up ? field.top - height - 2 : field.bottom + 2}px`;
      shell.keepInside(list, field.left);
      list.scrollTop = top;
    };
    const open = (field) => {
      close();
      shown = field;
      list.hidden = false;
      field.button.setAttribute("aria-expanded", "true");
      place();
      mark(rows.findIndex((row) => row.dataset.value === field.input.value));
    };
    const choose = (row) => {
      const { input } = shown;
      input.value = row.dataset.value;
      input.dispatchEvent(new Event("input", { bubbles: true }));
      close();
      input.focus();
    };
    list.addEventListener("mousedown", (e) => {
      e.preventDefault();
      const row = e.target.closest(".choice");
      if (row && shown) choose(row);
    });
    list.addEventListener("mousemove", (e) => {
      const row = e.target.closest(".choice");
      if (row && rows[at] !== row) mark(rows.indexOf(row), false);
    });
    addEventListener("resize", close);
    // What holds the field was scrolled: the list stays under the field.
    addEventListener("scroll", (e) => { if (shown && e.target !== list) place(); }, true);

    return (input) => {
      const box = el("span", "combo");
      input.replaceWith(box);
      const button = el("button"); // its arrow is drawn: see theme.css
      button.type = "button";
      button.tabIndex = -1; // the keyboard opens the list from the field
      button.setAttribute("aria-expanded", "false");
      button.title = t({ id: "window.choices.show.tip", defaultMessage: "Show the list", description: "Tooltip of the arrow button beside a text field such as Format: it opens the list of values to pick from." });
      button.setAttribute("aria-label", t({ id: "window.choices.show.aria", defaultMessage: "{field}: show the list", description: "Screen-reader name of the arrow button that opens a field's list of values; {field} is the field's name, such as Format." }, {
        field: input.getAttribute("aria-label") || t({ id: "window.choices.name", defaultMessage: "Choices", description: "Stands for the field's name in a list button's screen-reader name when the field has none: Choices: show the list." }),
      }));
      box.append(input, button);
      const field = { input, box, button };

      // mousedown, and not click, so the field keeps the focus.
      button.addEventListener("mousedown", (e) => {
        e.preventDefault();
        if (shown === field) { close(); return; }
        input.focus();
        open(field);
      });
      input.addEventListener("keydown", (e) => {
        const mine = shown === field;
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          e.preventDefault();
          if (!mine) open(field);
          else mark(Math.min(rows.length - 1, Math.max(0, at + (e.key === "ArrowDown" ? 1 : -1))));
        } else if (e.key === "Enter" && mine && at >= 0) {
          e.preventDefault();
          choose(rows[at]);
        } else if (e.key === "Escape" && mine) {
          e.preventDefault();
          e.stopPropagation(); // the key puts the list away and does nothing else: a step the field is in stays open
          close();
        }
      });
      input.addEventListener("blur", () => { if (shown === field) close(); });
      return box;
    };
  }

  // ---------------------------------------------------------- context menus --
  // The shell draws the system's menu; the page only says what was clicked.
  // A plain browser has no shell, and keeps its own menu.

  async function contextMenu(e) {
    const target = e.target;
    const row = target.closest("#files tr[data-id]");
    const folder = target.closest("#tree summary");
    let request;
    if (row) {
      // As in a file manager: a row outside the selection becomes the selection.
      const id = Number(row.dataset.id);
      if (!preview.items[rowIndex(id)]?.selected) {
        cursor = anchor = id;
        await select("set", [id]);
      }
      request = { kind: "files" };
    } else if (folder) {
      request = { kind: "folder", path: folder.dataset.path };
    } else if (target.closest("#list") && !target.closest("thead")) {
      request = { kind: "list" }; // beside the items: the folder that is shown
    } else if (target.matches('input[type="text"], input[type="number"], textarea')) {
      request = { kind: "edit" };
    } else if (String(getSelection()).trim()) {
      request = { kind: "text", text: String(getSelection()) };
    }
    if (menus && request) api("menu", { ...request, x: Math.round(e.clientX), y: Math.round(e.clientY) });
  }

  // ------------------------------------------------------------------- init --

  async function start(options = {}) {
    opts = options;
    const state = await api("state");
    shell.modeSwitcher($("mode"), state);
    const layout = shell.restore(state.layout);
    $("browse").hidden = !state.native;
    menus = state.menus;
    if (state.zooms) shell.zoomKeys();

    // A label's tooltip also describes the control it is for. Its text is
    // the control's name already: the page ties the two with for and id.
    document.querySelectorAll("label[for]").forEach((l) => {
      if (l.control && !l.control.title) l.control.title = l.title;
    });
    // The pattern editor is told what a panel's pattern is for: the name, or the whole name while the panel's
    // "Include extension" is on.
    document.querySelectorAll("input[data-reads]").forEach((input) => reads(input, input.dataset.reads, () => ({
      target: document.querySelector(`[data-field="${(input.dataset.field || "").split(".")[0]}.include_ext"]`)?.checked ? "full" : "name",
      use: "replace",
    })));
    // The tooltip of a text that always reads {tokens} says how to list them.
    tokenFields = state.token_fields || {};
    for (const [name, when] of Object.entries(tokenFields)) {
      const control = document.querySelector(`[data-field="${name}"]`);
      if (control && !when) control.title = `${control.title} ${t({ id: "window.tokens.tip", defaultMessage: "Type { for a list of tokens.", description: "Sentence added to the tooltip of a text field that takes tokens; the opening brace is the character to type." })}`.trim();
    }
    for (const p of panels()) {
      if (!p.reset) continue;
      const title = p.fs.querySelector("legend label").textContent.trim().replace(/\s*\(\d+\)$/, "");
      p.reset.title = t({ id: "window.panel.reset", defaultMessage: "Reset {panel}", description: "Tooltip and screen-reader name of the ↺ button beside a panel's title, which clears that panel; {panel} is the panel's title." }, { panel: title });
      p.reset.setAttribute("aria-label", p.reset.title);
      p.reset.addEventListener("click", () => {
        p.controls.forEach((c) => write(c, valueIn(defaults, c.dataset.field)));
        edited();
      });
    }
    for (const id of ["reset-all", "undo", "rename", "transfer"]) $(id).textContent = cased($(id).textContent);
    const choices = { "date-formats": state.date_formats };
    const lists = Object.fromEntries(Object.entries(choices).filter(([, groups]) => groups?.length).map(([name, groups]) => [name, choiceList(groups)]));
    // choices: a field an editor makes takes a list by its name, and comes back with its button.
    // reads: it comes back in the box that shows what it reads.
    await opts.editor?.start({ edited, select, layout, chain: wholeChain, load, glimpse, native: !!state.native, reads, choices: (input, name) => lists[name]?.(input) || input });
    document.querySelectorAll("input[data-choices]").forEach((input) => lists[input.dataset.choices]?.(input));
    tokenHelp.start(state.tokens || [], choices, opts.editor?.earlier);

    applyState(state);
    if ($("only-changes") && layout.only_changes) {
      $("only-changes").checked = true;
      ask("preview", { only_changes: true });
    }
    renderTree(layout.tree || {});
    initSplitter();
    initColumns(layout.columns);
    initSelection();
    document.addEventListener("contextmenu", (e) => {
      if (menus) e.preventDefault();
      contextMenu(e);
    });
    // With no menu to take it, the web view treats the right button let go
    // as a click: it would switch a checkbox.
    document.addEventListener("auxclick", (e) => { if (e.button === 2) e.preventDefault(); });

    document.addEventListener("input", (e) => {
      if (e.target.matches("[data-field]")) {
        edited();
        if (e.target.dataset.field === "filters.hidden") refreshTree(); // the tree shows hidden folders, or not, as the list does
      } else if (e.target.id === "only-changes") { shell.keep({ only_changes: e.target.checked }); push(); }
    });
    // A number field left empty shows, once it is left, the number that is used.
    document.addEventListener("focusout", (e) => {
      const c = e.target;
      if (c.matches?.('input[type="number"][data-field]') && c.value.trim() === "") c.value = valueIn(defaults, c.dataset.field) ?? 0;
    });
    $("path").addEventListener("keydown", (e) => {
      // Not the Enter that ends a composed character, nor the one of ⌘↩, which renames.
      if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229 && !e.metaKey && !e.ctrlKey) openFolder($("path").value, true);
    });
    $("up").addEventListener("click", () => openFolder(preview.parent));
    $("browse").addEventListener("click", () => ask("browse", {}).then(() => showInTree()));
    $("transfer").addEventListener("click", () => shell.transfer(applyState));
    $("assist")?.addEventListener("click", () => assist.open(applyState)); // AI assist: /assist.js
    $("reset-all").addEventListener("click", resetAll);
    $("rename").addEventListener("click", rename);
    $("undo").addEventListener("click", undo);
    document.querySelectorAll("th[data-sort]").forEach((th) => th.addEventListener("click", () => {
      if (imported) return;
      const key = th.dataset.sort;
      sort = sort === key ? `-${key}` : sort === `-${key}` ? "" : key;
      edited();
    }));

    // ⌘↩ / Ctrl+Enter renames. Outside text fields, where they keep their
    // usual meaning, ⌘Z / Ctrl+Z undoes the rename, ⌘A / Ctrl+A selects
    // every item and ⇧⌘A / Ctrl+Shift+A none. The menu bar shows these
    // keys next to its entries, and its Edit menu does the same for a text
    // field: see cmd/brr-gui/keys.go.
    document.addEventListener("keydown", (e) => {
      // A dialog is in front: its keys are its own, and nothing behind it is renamed.
      if (document.querySelector("dialog[open]")) return;
      const mod = MAC ? e.metaKey : e.ctrlKey;
      const typing = e.target.matches?.('input[type="text"], input[type="number"], textarea');
      // The letter as typed, or the key's place where the keyboard types no Latin letter there.
      const letter = (l) => (/^[a-z]$/i.test(e.key) ? e.key.toLowerCase() === l : e.code === `Key${l.toUpperCase()}`);
      if (mod && e.key === "Enter") { e.preventDefault(); rename(); }
      else if (mod && !e.shiftKey && letter("z") && !typing) { e.preventDefault(); undo(); }
      else if (mod && !e.shiftKey && letter("a") && !typing) { e.preventDefault(); select("all"); }
      else if (mod && e.shiftKey && letter("a") && !typing) { e.preventDefault(); selectNone(); }
    });

    shell.onMenu({
      rename,
      "undo-rename": undo,
      "select-all": () => select("all"),
      "select-none": selectNone,
      "reset-rules": resetAll,
      refresh: () => { ask("preview", { rescan: true, only_changes: onlyChanges() }); refreshTree(); },
      highlight: () => ask("preview", { only_changes: onlyChanges() }), // View → Highlight Changes: the marks are made another way
      transfer: () => shell.transfer(applyState),
      assist: () => assist.open(applyState),
      opened: () => ask("preview", { only_changes: onlyChanges() }).then(() => showInTree()),
      "show-tags": shell.fileTags, // of a file's context menu: Show File Tags
    });
    window.addEventListener("focus", watch);
    document.addEventListener("visibilitychange", watch);
    watch();
    // Outside a text field, the Edit menu is the list's.
    shell.onEdit({ undo, "select-all": () => select("all") });
  }

  return { start, diff, marked }; // diff and marked: for the check, which tries them on names of its own
})();
