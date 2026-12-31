// The pictures of the user guide: what each one shows, and the part of the
// page it keeps. shots.swift loads this into every page of the app and asks
// for one picture after the other:
//
//   tour.prepare(i)  sets the folder, the rules and the mode, and names the page to open
//   tour.stage(i)    uses that page as a person would, and gives the part to keep
//
// A picture has a name (its file in wiki/images), a size of the window, a
// folder of the demo home, rules as a config file, and what is selected.
// `stage` does the rest; `keep` lists the elements the picture is cut to
// (the whole window without it), `pad` the room left around them. `optional`
// marks a picture that needs what a machine may lack: it is left as it was
// when it cannot be taken.
(() => {
  const HERO = `
version: 1
actions:
  - type: template
    text: Lisbon
  - type: add_date
    format: YYYY-MM-DD
    at: end
  - type: numbering
    width: 2
  - type: extension
    mode: lower
`;
  const SONGS = `
version: 1
actions:
  - type: template
    text: "{audio.track:2} {audio.title}"
`;

  const shots = [
    { name: "window-classic", mode: "classic", rules: HERO },
    { name: "toolbar", mode: "classic", rules: HERO, keep: ["header.pathbar"], pad: 6 },
    { name: "list", mode: "classic", rules: HERO, keep: ["main.browser"], pad: 6 },
    { name: "classic-panels", mode: "classic", rules: HERO, keep: ["section.rules", "section.bottom", "footer"], pad: 6 },
    {
      name: "problems", mode: "classic", keep: ["#list", "section.bottom", "footer"], pad: 6,
      rules: "version: 1\nactions:\n  - type: remove_chars\n    count: 2\n    from: end\n",
    },
    { name: "window-recipe", mode: "recipe", rules: HERO, height: 700 },
    {
      name: "recipe-palette", mode: "recipe", rules: HERO, keep: [".palette", ".shelves"], pad: 6,
      async stage() {
        click("#saved .chip.save");
        await type("#saved form input", "Trip photos");
        click("#saved form button");
      },
    },
    {
      name: "recipe-step", mode: "recipe", keep: ["#steps"], pad: 6,
      rules: "version: 1\nactions:\n  - type: replace\n    find: IMG_\n    with: Lisbon_\n  - type: case\n    to: lower\n    target: extension\n",
      async stage() { click("#steps li .open"); },
    },
    {
      name: "recipe-filter", mode: "recipe", folder: "Downloads", select: "none", keep: [".palette", "#steps"], pad: 6,
      async stage() {
        click("#filter");
        await type("#steps li input[type=text]", "*.pdf;*.docx");
      },
    },
    {
      name: "tokens", mode: "recipe", folder: "Music/Night Trains", rules: SONGS, height: 560, keep: ["#steps", "#token-list"], pad: 6,
      typing: true, // the list of tokens shows while its field has the keyboard
      async stage() {
        const field = $("#steps li input[type=text]");
        field.focus();
        await type(field, "{audio.track:2} {audio.title} {au");
      },
    },
    {
      name: "tags-step", mode: "recipe", folder: "Music/Night Trains", height: 640,
      rules: SONGS + "  - type: set_tag\n    field: audio.album_artist\n    text: \"{audio.artist}\"\n",
    },
    {
      name: "tags-dialog", mode: "recipe", folder: "Music/Night Trains", select: "first", keep: ["dialog[open]"], pad: 24,
      async stage() { shell.fileTags(); },
    },
    {
      name: "pattern-editor", mode: "recipe", keep: ["dialog[open]"], pad: 24,
      rules: "version: 1\nactions:\n  - type: regex\n    pattern: \"x\"\n    with: \"$2$1\"\n",
      async stage() {
        click('#steps li button[aria-label="Open the pattern editor"]');
        await settle();
        await type("#regex-pattern", "(\\d{2})(\\d{2})$");
      },
    },
    {
      name: "import-export", mode: "classic", rules: HERO, keep: ["dialog[open]"], pad: 24,
      async stage() {
        click("#transfer");
        await settle();
        const as = $("dialog[open] select");
        as.value = [...as.options].find((o) => /YAML/.test(o.textContent)).value;
        as.dispatchEvent(new Event("change", { bubbles: true }));
      },
    },
    {
      // Needs an AI model that is ready on this machine, such as Apple Intelligence.
      name: "ai", mode: "classic", optional: true, keep: ["dialog[open]"], pad: 24,
      async stage() {
        click("#assist");
        await settle();
        await type("#assist-text", "replace IMG with Lisbon and put the date first");
        if ($("#assist-create").disabled) throw new Error("the model on offer is not ready");
        click("#assist-create");
        await sleep(500);
        await until(() => !shown("#assist-working"), 90000);
        if (!shown("#assist-take")) throw new Error(`the model gave no rules that can be used: ${$("#assist-problem").textContent.trim()}`);
      },
    },
  ];

  // What the pages are used with.

  const $ = (what) => (typeof what === "string" ? document.querySelector(what) : what);
  const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
  const shown = (selector) => { const e = $(selector); return !!e && !e.hidden && e.getClientRects().length > 0; };

  function need(selector) {
    const found = $(selector);
    if (!found) throw new Error(`nothing matches ${selector}`);
    return found;
  }

  const click = (selector) => need(selector).click();

  /** Writes a text into a field as typing does: the pages listen for `input`. */
  async function type(selector, text) {
    const field = need(selector);
    field.value = text;
    if (field.setSelectionRange) field.setSelectionRange(text.length, text.length);
    field.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
  }

  async function until(done, limit = 10000) {
    for (const start = Date.now(); !done();) {
      if (Date.now() - start > limit) throw new Error("waited too long");
      await sleep(100);
    }
  }

  // The requests under way: a page has settled when none is, and none ended
  // just now. An edit leaves the page a moment after it was typed.
  let flying = 0, ended = 0;
  const fetch = window.fetch;
  window.fetch = (...request) => {
    flying++;
    return fetch(...request).finally(() => { flying--; ended = Date.now(); });
  };
  async function settle() {
    await sleep(300);
    await until(() => !flying && Date.now() - ended > 300 && [...document.images].every((image) => image.complete), 30000);
  }

  async function post(path, body) {
    const answer = await fetch(`/api/${path}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!answer.ok) throw new Error(`${path}: ${await answer.text()}`);
  }

  const tour = {
    list: () => shots.map((shot) => ({ name: shot.name, width: shot.width || 1280, height: shot.height || 800, optional: !!shot.optional })),

    async prepare(index) {
      const shot = shots[index];
      await post("reset", {});
      await post("open", { path: `${window.tourHome}/${shot.folder || "Pictures/Lisbon"}` });
      if (shot.rules) await post("import", { text: shot.rules });
      await post("mode", { id: shot.mode });
      return `/modes/${shot.mode}/`;
    },

    async stage(index) {
      const shot = shots[index];
      await until(() => $("#files"));
      await settle();
      const select = shot.select || "all";
      if (select === "all") document.dispatchEvent(new KeyboardEvent("keydown", { key: "a", code: "KeyA", metaKey: true, ctrlKey: true, bubbles: true }));
      if (select === "first") need("#files tr").dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0, detail: 1 }));
      await settle();
      if (shot.stage) await shot.stage();
      await settle();
      // The demo home is written as a home is, so that a picture is the same wherever it is taken.
      const path = $("#path");
      if (path) path.value = path.value.replace(window.tourHome, "/Users/sam");
      // The app's window has Browse…, which a page served to a browser hides.
      const browse = $("#browse");
      if (browse) browse.hidden = false;
      if (!shot.typing) document.activeElement?.blur?.(); // no field is marked as the one typed in
      await sleep(200);

      const wide = document.documentElement.clientWidth, tall = document.documentElement.clientHeight;
      if (!shot.keep) return [0, 0, wide, tall];
      let left = wide, top = tall, right = 0, bottom = 0;
      for (const selector of shot.keep) {
        const box = need(selector).getBoundingClientRect();
        left = Math.min(left, box.left); top = Math.min(top, box.top);
        right = Math.max(right, box.right); bottom = Math.max(bottom, box.bottom);
      }
      const pad = shot.pad || 0;
      left = Math.max(0, Math.floor(left - pad)); top = Math.max(0, Math.floor(top - pad));
      right = Math.min(wide, Math.ceil(right + pad)); bottom = Math.min(tall, Math.ceil(bottom + pad));
      return [left, top, right - left, bottom - top];
    },
  };
  window.tour = tour;
})();
