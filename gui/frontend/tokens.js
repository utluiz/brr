// Completion of {tokens}, for every mode. In a text field that reads
// tokens, a { opens a list of them at the cursor: what is typed after it
// narrows the list, and Return or Tab takes a token. After a colon the list
// shows the token's option: the date formats for a date, the ways to keep
// part of a text. So nobody has to know the tokens by heart, and no mode
// spends room on a list of them.
//
// The tokens and their words are the engine's: see TokenSpec in
// gui/steps.go. A mode marks the fields that read tokens with
// data-tokens="yes", from what the engine says of each field. This file
// never decides that, and never checks what is typed: the engine does, as
// for any other text.
//
//   tokenHelp.start(tokens, lists, earlier)   once; lists is { "date-formats": [...] };
//       earlier(input), if the mode has steps, gives the types of the steps
//       that run before the one the field is in

const tokenHelp = (() => {
  const { MAC, el, t } = shell;
  const NAME = /^[a-z0-9_.]*$/i;
  const HINT = t({ id: "tokens.field.hint", defaultMessage: "{ for tokens", description: "Hint in an empty text field that reads tokens, while the cursor is in it: typing { opens the list of tokens." }); // shown in an empty field while the cursor is in it
  // Words of a description that say nothing about a token. A catalogue gives its language's own.
  const DULL = new Set(t({ id: "tokens.match.skipped_words", defaultMessage: "a an and are as by each for from gave goes how in is it its of on one or such that the to up was with without", description: "Not shown: common words, separated by spaces, that are skipped when typed letters are matched against the tokens' descriptions; each language gives its own." }).split(" "));
  /** A text in lower case and without its accents, as it is typed to find a token: "extensão" is "extensao". */
  const plain = (text) => text.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "");

  let tokens = [];        // in the order of the list: group by group
  let lists = {};
  let earlier = () => [];  // the types of the steps before a field's own: see start()
  let box;                // the list
  let field = null;       // the field the list is open for
  let place = null;       // where the cursor is in its text: see locate()
  let rows = [];          // the entries that can be taken: { node, token, take() }
  let at = -1;            // the entry the keyboard is on
  let picked = false;     // the arrow keys chose it
  let loose = false;      // the entries are examples: the keyboard is on none until an arrow key
  let shut = null;        // { field, start }: Escape put the list away for this token
  let putting = false;    // this file is changing the text

  const takes = (node) => !!node?.matches?.("input[data-tokens]") && !node.readOnly && !node.disabled;
  const capital = (s) => s.charAt(0).toUpperCase() + s.slice(1);

  // ---------------------------------------------------- where the cursor is --

  /**
   * Where the cursor is in a field's text, read as the engine reads it
   * (parseTemplate in core/token.go): {{ and }} are braces, ${name} is a
   * group of a match. Returns null outside a token, else
   *   start, close   the index of the token's { and of its }, -1 with none yet
   *   stage          "name", "option" or "fallback"
   *   token          the token, in the last two
   *   typed          that part of the token, up to the cursor
   *   from, to       the text an entry replaces
   */
  function locate(text, caret) {
    for (let i = 0; i < caret; i++) {
      const two = text.slice(i, i + 2);
      if (two === "{{" || two === "}}" || two === "$$") { i++; continue; }
      if (two === "${") {
        const end = text.indexOf("}", i);
        if (end < 0 || end >= caret) return null;
        i = end;
        continue;
      }
      if (text[i] !== "{") continue;
      const close = tokenEnd(text, i);
      if (close >= 0 && close < caret) { i = close; continue; }
      return inside(text, caret, i, close);
    }
    return null;
  }

  /**
   * The index of the } that closes the token whose { is at start, or -1.
   * A fallback may hold tokens, so braces nest: tokenEnd in core/token.go.
   */
  function tokenEnd(text, start) {
    let depth = 0;
    for (let i = start; i < text.length; i++) {
      if (text[i] === "{" && i > start && text[i + 1] === "{") i++;
      else if (text[i] === "{") depth++;
      else if (text[i] === "}" && --depth === 0) return i;
    }
    return -1;
  }

  function inside(text, caret, start, close) {
    const end = close < 0 ? text.length : close;
    const body = text.slice(start + 1, caret);
    const colon = body.indexOf(":"), bar = body.indexOf("|");
    const name = body.slice(0, Math.min(colon < 0 ? body.length : colon, bar < 0 ? body.length : bar));
    if (!NAME.test(name)) return null;
    if (colon < 0 && bar < 0) {
      // The name runs on to the first character a name cannot hold.
      let to = caret;
      while (to < end && NAME.test(text[to])) to++;
      return { start, close, stage: "name", typed: name, from: start + 1, to };
    }
    const token = tokens.find((t) => t.name === name.toLowerCase());
    if (!token) return null;
    if (bar >= 0) {
      // A fallback is a text of its own, and may hold tokens: {audio.title|{name}}.
      const first = start + 1 + bar + 1;
      const inner = locate(text.slice(first, end), caret - first);
      if (!inner) return { start, close, stage: "fallback", token };
      for (const key of ["start", "close", "from", "to"]) if (inner[key] >= 0) inner[key] += first;
      return inner;
    }
    // The option ends where the fallback starts. A token with no closing
    // brace yet has no end: what follows the cursor stays.
    const next = text.indexOf("|", caret);
    const to = close < 0 ? caret : next >= 0 && next < close ? next : close;
    return { start, close, stage: "option", token, typed: body.slice(colon + 1), from: start + 1 + colon + 1, to };
  }

  // ------------------------------------------------------------- the list --

  /** How well a token answers what was typed: 0 is best, -1 is not at all. */
  function rank(token, typed) {
    const name = token.name;
    if (name.startsWith(typed)) return 0;
    if (name.split(/[._]/).some((part) => part.startsWith(typed))) return 1;
    if (name.includes(typed)) return 2;
    const words = plain(token.help).split(/[^a-z0-9]+/);
    return words.some((word) => !DULL.has(word) && word.startsWith(typed)) ? 3 : -1;
  }

  function addRow(node, token, take) {
    node.id = `token-choice-${rows.length}`;
    node.setAttribute("role", "option");
    rows.push({ node, token, take });
    box.append(node);
  }

  function nameRows(typed) {
    // A token that only a step gives a value, such as {column}, is listed after such a step.
    const before = earlier(field) || [];
    const usable = tokens.filter((token) => !token.after || before.includes(token.after));
    const found = typed
      ? usable.map((token) => [rank(token, typed), token]).filter(([n]) => n >= 0).sort((a, b) => a[0] - b[0]).map(([, token]) => token)
      : usable;
    let group = "";
    for (const token of found) {
      if (!typed && token.group !== group) {
        group = token.group;
        box.append(el("div", "group", group));
      }
      const row = el("div", "choice");
      row.append(el("span", "value", `{${token.name}}`), el("span", "help", token.help));
      addRow(row, token, (stay) => takeToken(token, stay));
    }
    if (!found.length) box.append(el("div", "info", t({ id: "tokens.list.none", defaultMessage: "No token matches “{typed}”. For a brace itself, write {{.", description: "Shown in the token list when no token fits; {typed} is what was typed, brace included, such as {nam; {{ stays as it is." }, { typed: `{${typed}` })));
  }

  function optionRows(token, typed) {
    box.append(el("div", "info", token.option ? `${capital(token.option)}.` : t({ id: "tokens.option.none", defaultMessage: "This token takes no option.", description: "Shown at the top of the token list after a colon is typed in a token that has no option." })));
    // Examples stay as they are while numbers are typed: they show how, and a click or an arrow key takes one.
    loose = !!token.examples;
    for (const eg of token.examples || []) {
      const row = el("div", "choice");
      row.append(el("span", "value", eg.value), el("span", "help", eg.help));
      addRow(row, null, () => takeOption(eg.value));
    }
    if (token.option_kind !== "date_format") return;
    // What is typed is the start of a format: MM is a month and mm minutes, so the case counts.
    for (const group of lists["date-formats"] || []) {
      const formats = group.formats.filter((f) => f.format.startsWith(typed));
      if (formats.length) box.append(el("div", "group", group.title));
      for (const f of formats) {
        const row = el("div", "choice");
        row.append(el("span", "value", f.format), el("span", "eg", f.example), el("span", "note", f.note || ""));
        addRow(row, null, () => takeOption(f.format));
      }
    }
  }

  /** The words under the list: what more the token under the keyboard takes. */
  function foot() {
    const node = box.querySelector(".foot");
    node.replaceChildren();
    // {key} in a text is where the key to type goes.
    const line = (key, text) => {
      const div = el("div");
      const [before, after] = text.split(/\{key\}/);
      if (key && after !== undefined) div.append(before, el("kbd", "", key), after);
      else div.append(text);
      node.append(div);
    };
    const token = place.stage === "name" ? rows[at]?.token : place.token;
    if (!token || place.stage === "fallback") return;
    // Always two lines for a name, so the list keeps its height from one token to the next.
    if (place.stage === "name") line(token.option ? ":" : "", token.option
      ? t({ id: "tokens.foot.option", defaultMessage: "Type {key} to set the {option}.", description: "Line at the foot of the token list; {key} is the key to type, a colon; {option} says what the token's option is." }, { option: token.option })
      : t({ id: "tokens.foot.option.none", defaultMessage: "It takes no option.", description: "Line at the foot of the token list for a token without an option; “It” is the token the keyboard is on." }));
    line("|", t({ id: "tokens.foot.fallback", defaultMessage: "Type {key} to give a text for when it is empty.", description: "Line at the foot of the token list; {key} is the key to type, |, drawn as a key cap; “it” is the token." }));
  }

  function mark(i, scroll = true) {
    at = i;
    rows.forEach((row, n) => row.node.classList.toggle("at", n === i));
    if (rows[i]) field.setAttribute("aria-activedescendant", rows[i].node.id);
    else field.removeAttribute("aria-activedescendant");
    foot();
    if (scroll) rows[i]?.node.scrollIntoView({ block: "nearest" });
  }

  const meter = document.createElement("canvas").getContext("2d");

  /** The x of a character of the field's text, in the window. */
  function xOf(input, index) {
    const style = getComputedStyle(input), r = input.getBoundingClientRect();
    meter.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
    const x = r.left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft)
      + meter.measureText(input.value.slice(0, index)).width - input.scrollLeft;
    return Math.min(r.right, Math.max(r.left, x));
  }

  /** Under the token if the list fits there, else on the side of the field with more room. */
  function arrange() {
    const r = field.getBoundingClientRect();
    box.style.maxHeight = "none";
    const full = box.offsetHeight, below = innerHeight - r.bottom - 8, above = r.top - 8;
    const up = below < full && above > below;
    const height = Math.min(full, up ? above : below);
    box.style.maxHeight = `${height}px`;
    box.style.top = `${up ? r.top - height - 2 : r.bottom + 2}px`;
    const x = xOf(field, place.start < 0 ? place.from : place.start);
    box.style.left = `${Math.max(8, Math.min(x - 9, innerWidth - box.offsetWidth - 8))}px`;
  }

  function close() {
    if (!field) return;
    box.hidden = true;
    field.removeAttribute("aria-activedescendant");
    field = place = null;
    rows = [];
    at = -1;
  }

  /**
   * Shows the list for where the cursor is, or puts it away. asked is for
   * the keys that ask for the list: it then opens outside a token too, and
   * the token taken goes where the cursor is.
   */
  function update(input, asked = false) {
    const from = input.selectionStart, to = input.selectionEnd;
    let where = from === to ? locate(input.value, from) : null;
    if (!where) shut = null;
    if (!where && asked) where = { start: -1, close: -1, stage: "name", typed: "", from, to };
    if (asked) shut = null;
    if (!where || !tokens.length || (shut && shut.field === input && shut.start === where.start)) { close(); return; }

    if (field && field !== input) close();
    field = input;
    place = where;
    rows = [];
    picked = false;
    loose = false;
    box.replaceChildren();
    if (where.stage === "name") nameRows(where.typed.toLowerCase());
    else if (where.stage === "option") optionRows(where.token, where.typed);
    else box.append(el("div", "info", t({ id: "tokens.fallback.info", defaultMessage: "The text to use when {token} is empty.", description: "Shown in the token list while the fallback text is typed after | ; {token} is the token in braces, such as {audio.title}." }, { token: `{${where.token.name}}` })));
    box.append(el("div", "foot"));
    box.hidden = false;
    box.scrollTop = 0;
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-controls", box.id);
    mark(rows.length && !loose ? 0 : -1, false);
    arrange();
  }

  // -------------------------------------------------------------- taking --

  /** Changes part of the field's text as typing would, so the field's own undo knows of it. */
  function replace(from, to, text, caret) {
    const input = field, want = input.value.slice(0, from) + text + input.value.slice(to);
    putting = true;
    if (document.activeElement !== input) input.focus();
    input.setSelectionRange(from, to);
    let done = false;
    try { done = document.execCommand("insertText", false, text); } catch { /* the field is set below */ }
    if (!done || input.value !== want) {
      input.value = want;
      input.dispatchEvent(new Event("input", { bubbles: true }));
    }
    putting = false;
    input.setSelectionRange(caret, caret);
    update(input);
  }

  /**
   * Writes a token's name where the cursor is, and its braces where they
   * are missing. The cursor goes after the token; with stay it stops after
   * the name, for the : or | that is about to be typed.
   */
  function takeToken(token, stay = false) {
    const { start, close, from, to } = place;
    const bare = start < 0;
    const text = bare ? `{${token.name}}` : close < 0 ? `${token.name}}` : token.name;
    const nameEnd = from + (bare ? 1 : 0) + token.name.length;
    const closes = bare || close < 0 || field.value[to] === "}";
    replace(from, to, text, stay || !closes ? nameEnd : nameEnd + 1);
  }

  function takeOption(value) {
    const { close, from, to } = place;
    const closes = close < 0 || field.value[to] === "}";
    replace(from, to, close < 0 ? `${value}}` : value, from + value.length + (closes ? 1 : 0));
  }

  // -------------------------------------------------------------- events --

  function onInput(e) {
    if (putting || e.isComposing || !takes(e.target)) return;
    update(e.target);
  }

  function onKey(e) {
    const input = e.target;
    if (e.isComposing || !takes(input)) return;
    const used = () => { e.preventDefault(); e.stopPropagation(); };
    // The keys that ask for the list: Ctrl+Space, and on a Mac, where the
    // system may keep that one for itself, Option+Escape.
    if ((e.key === " " && e.ctrlKey && !e.metaKey && !e.altKey) || (MAC && e.key === "Escape" && e.altKey)) {
      used();
      update(input, true);
      return;
    }
    // A } typed at the } that closes the token goes over it: the list wrote
    // that one when the token was taken, and a second would be a mistake.
    const caret = input.selectionStart;
    if (e.key === "}" && !e.metaKey && !e.ctrlKey && caret === input.selectionEnd && input.value[caret] === "}" && locate(input.value, caret)) {
      used();
      input.setSelectionRange(caret + 1, caret + 1);
      update(input);
      return;
    }
    if (box.hidden || field !== input) return;
    if (!input.isConnected) { close(); return; }
    const plain = !e.metaKey && !e.ctrlKey && !e.altKey;
    // Something was typed or chosen: Tab, : and | are about the entry, not the field.
    const sure = picked || !!place.typed;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!rows.length) return;
      used();
      picked = true;
      mark(Math.min(rows.length - 1, Math.max(0, at + (e.key === "ArrowDown" ? 1 : -1))));
    } else if ((e.key === "Enter" || (e.key === "Tab" && sure)) && plain && !e.shiftKey && rows[at]) {
      used();
      rows[at].take();
    } else if (e.key === "Escape") {
      used();
      shut = { field: input, start: place.start };
      close();
    } else if ((e.key === ":" || e.key === "|") && place.stage === "name" && sure) {
      // The name is completed, and the key then types itself after it.
      const token = tokens.find((t) => t.name === place.typed.toLowerCase()) || rows[at]?.token;
      if (token && (e.key === "|" || token.option)) takeToken(token, true);
    }
  }

  /** The cursor moved without a change of the text: the list follows, or goes. */
  function onMove(e) {
    if (box.hidden || e.target !== field) return;
    if (e.type === "mouseup" || ["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) update(field);
  }

  function onFocus(e) {
    const input = e.target;
    if (!takes(input) || input.placeholder) return;
    input.placeholder = HINT;
    input.dataset.tokensHint = "yes";
  }

  function onBlur(e) {
    const input = e.target;
    if (input.dataset?.tokensHint) {
      input.placeholder = "";
      delete input.dataset.tokensHint;
    }
    if (input === field) close();
  }

  const rowOf = (e) => rows.findIndex((row) => row.node.contains(e.target));

  function start(list, more = {}, before) {
    // Group by group, each group where its first token is in the engine's order.
    const groups = [...new Set(list.map((token) => token.group))];
    tokens = groups.flatMap((group) => list.filter((token) => token.group === group));
    lists = more;
    if (before) earlier = before;

    box = el("div", "choices token-list");
    box.id = "token-list";
    box.setAttribute("role", "listbox");
    box.setAttribute("aria-label", t({ id: "tokens.list.aria", defaultMessage: "Tokens", description: "Name, for screen readers, of the list of tokens that opens in a text field; a token is a placeholder such as {name}." }));
    box.hidden = true;
    document.body.append(box);
    // mousedown, and not click, so the field keeps the cursor.
    box.addEventListener("mousedown", (e) => {
      e.preventDefault();
      rows[rowOf(e)]?.take();
    });
    box.addEventListener("mousemove", (e) => {
      const i = rowOf(e);
      if (i >= 0 && i !== at) mark(i, false);
    });

    // Before the mode's own handlers: a key the list takes is not theirs.
    document.addEventListener("input", onInput, true);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("keyup", onMove, true);
    document.addEventListener("mouseup", onMove, true);
    document.addEventListener("focusin", onFocus, true);
    document.addEventListener("focusout", onBlur, true);
    addEventListener("resize", close);
    // The field moved under the list. The list itself may scroll, and so may
    // what does not hold the field, and the field's own text as it grows.
    addEventListener("scroll", (e) => { if (field && e.target !== field && e.target.contains?.(field)) close(); }, true);
  }

  return { start, locate };
})();
