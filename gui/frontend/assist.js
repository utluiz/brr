// AI assist: rules from a request in plain words. A model writes them,
// the dialog says each one as a sentence and shows what they would do to
// the names, and they become the rules only when the user takes them: until
// then nothing of the session changes. Taking them is an import of the
// proposal. The same rules as a config file are one click away, to copy or
// to save. See gui/assist.go.
//
// The model is one on this computer or a service on the internet, used with
// a key of the user's own. A service gets the request and some of the names,
// so the dialog says where they go before a key is saved, and under the
// picker whenever such a model is chosen. See gui/assist_remote.go.
//
// A service bills its use, so "Charges may apply" stands beside such a
// model, here and in the pattern editor (/regex.js), which asks the same
// models: see charges.
//
// Every mode loads this file after /shell.js.

const assist = (() => {
  const { el, api, t, plural, cased } = shell;

  let dialog;      // built at the first use, and kept: the request stays in it
  let taken;       // what gets the new state when a proposal is taken
  let models = []; // the picker's entries
  let proposal;    // what the model proposed last, until it is taken or discarded
  let asking = false;
  let following;   // the timer that follows a download
  let install;     // the download that is under way, or how the last one ended
  let saves = false; // the system's dialog for saving a file is there
  let setting = false; // a key or a service's settings are being saved
  let filled;        // the service whose settings the fields show
  let deleting = false; // the user is asked whether the chosen model is to be deleted
  const listed = {}; // the models each service offers, once asked

  let notice;        // "Charges may apply", beside the picker: see charges
  let closed;        // what is told when the dialog is put away, if it was opened for another dialog

  const $ = (id) => dialog.querySelector(`#assist-${id}`);
  const chosen = () => models.find((m) => m.id === $("model").value);

  // ---------------------------------------------------------------- charges --
  // A service on the internet bills by the token: for what is sent to it and
  // for what it answers. Wherever such a model is chosen, a warning sign and
  // "Charges may apply" stand beside the picker. Under the pointer, with the
  // keyboard on it, or once it is clicked, it says the rest: what a request
  // holds, and about how many tokens it takes. The numbers are measured on
  // the prompts themselves: see usageOf in gui/assist_remote.go.

  // A number of tokens as an estimate is said: to the nearest hundred, or ten.
  const about = (n) => (n >= 1000 ? Math.round(n / 100) * 100 : Math.round(n / 10) * 10).toLocaleString(shell.lang);

  /**
   * Makes the notice of a dialog: the button with the given id, to put beside
   * the dialog's picker, and what it says. kind is what the dialog asks a
   * model for, "rules" or "pattern". show(model) shows it for a model that
   * may cost money, and hides it for any other.
   */
  function charges(owner, id, kind) {
    const button = el("button", "caution", t({ id: "assist.charges", defaultMessage: "Charges may apply", description: "Warning beside the model list of an AI dialog, after a warning sign, while the chosen model runs at a service on the internet that bills for its use." }));
    button.type = "button";
    button.id = id;
    button.hidden = true;
    const tip = el("div", "tip");
    tip.id = `${id}-tip`;
    tip.setAttribute("role", "tooltip");
    tip.hidden = true;
    button.setAttribute("aria-describedby", tip.id);
    button.setAttribute("aria-expanded", "false");
    owner.append(tip);

    let pinned = false; // a click keeps the words on show until the next one
    let leaving;
    const place = () => {
      const at = button.getBoundingClientRect();
      tip.style.top = `${at.bottom + 4}px`;
      shell.keepInside(tip, at.left);
      // Over the notice, where there is no room under it.
      if (at.bottom + 4 + tip.offsetHeight > innerHeight - 8) tip.style.top = `${Math.max(8, at.top - 4 - tip.offsetHeight)}px`;
    };
    const open = () => {
      clearTimeout(leaving);
      if (!tip.hidden) return;
      tip.hidden = false;
      button.setAttribute("aria-expanded", "true");
      place();
    };
    const close = () => {
      clearTimeout(leaving);
      pinned = false;
      tip.hidden = true;
      button.setAttribute("aria-expanded", "false");
    };
    // The pointer may cross from the notice to its words, to read or to select them.
    const leave = () => { if (!pinned) leaving = setTimeout(close, 150); };
    button.addEventListener("mouseenter", open);
    button.addEventListener("mouseleave", leave);
    tip.addEventListener("mouseenter", () => clearTimeout(leaving));
    tip.addEventListener("mouseleave", leave);
    button.addEventListener("focus", open);
    button.addEventListener("blur", () => { if (!pinned) close(); });
    button.addEventListener("click", () => {
      if (pinned) return close();
      pinned = true;
      open();
    });
    owner.addEventListener("pointerdown", (e) => { if (pinned && !tip.contains(e.target) && !button.contains(e.target)) close(); });
    // Escape puts the words away first, and the dialog only after that.
    owner.addEventListener("cancel", (e) => {
      if (tip.hidden) return;
      e.preventDefault();
      close();
    });
    owner.addEventListener("close", close);

    const how = {
      rules: () => t({ id: "assist.charges.how.rules", defaultMessage: "Each request sends the app's own instructions, which list the rules a recipe can use, followed by what you typed and a few file names from the folder. The model answers with the rules as a short JSON text.", description: "Second paragraph of the words under “Charges may apply” in the AI dialog that creates rules: how a request to a model is made up." }),
      pattern: () => t({ id: "assist.charges.how.pattern", defaultMessage: "Each request sends the app's own instructions on how a pattern is written, followed by what you typed and a few file names from the folder. The model answers with the pattern and a sentence that explains it, as a short JSON text.", description: "Second paragraph of the words under “Charges may apply” in the pattern editor: how a request to a model is made up." }),
    };

    function show(model) {
      const service = model?.service;
      button.hidden = !service?.charges;
      if (button.hidden) return close();
      const usage = service.usage?.[kind];
      tip.replaceChildren(...[
        t({ id: "assist.charges.credits", defaultMessage: "Using {name} is likely to consume credits of your account.", description: "First paragraph of the words under “Charges may apply” in an AI dialog; {name} is the name of the chosen service or model." }, { name: model.name }),
        how[kind](),
        usage ? t({ id: "assist.charges.estimate", defaultMessage: "One request takes about {sent} tokens sent, {built_in} of them the app's own instructions, and about {received} received.", description: "Last paragraph of the words under “Charges may apply” in an AI dialog: an estimate; {sent}, {built_in} and {received} are rounded numbers of tokens, such as 3,300. A token is the unit an AI service bills by, about three quarters of a word." },
          { sent: about(usage.built_in + usage.request), built_in: about(usage.built_in), received: about(usage.answer) }) : "",
      ].filter(Boolean).map((says) => el("p", "", says)));
      if (!tip.hidden) place();
    }
    return { button, tip, show };
  }

  function build() {
    dialog = el("dialog", "assist");
    dialog.setAttribute("aria-labelledby", "assist-title");
    dialog.innerHTML = `
      <h2 id="assist-title">${t({ id: "assist.title", defaultMessage: "Create rules with AI", description: "Title of the dialog where a request in plain words becomes rules, written by an AI model." })}</h2>
      <p>${t({ id: "assist.intro", defaultMessage: "Say what the names should become. A model writes the rules, and you see what they do before you use them.", description: "Introduction at the top of the AI assist dialog, under its title." })}</p>
      <textarea id="assist-text" rows="3" spellcheck="false"
        aria-label="${t({ id: "assist.request.aria", defaultMessage: "What the names should become", description: "Name, for screen readers, of the field of the AI dialog where the request is typed." })}"
        title="${t({ id: "assist.request.tip", defaultMessage: "Return creates the rules; Shift+Return starts a new line", description: "Tooltip of the request field of the AI dialog; Return is the key also called Enter." })}"
        placeholder="${t({ id: "assist.request.hint", defaultMessage: "For example: remove “copy of” from the start and put the date last", description: "Example of a request, shown in the empty request field of the AI dialog." })}"></textarea>
      <div class="line">
        <label for="assist-model">${t({ id: "assist.model", defaultMessage: "Model", description: "Label of the dropdown of the AI dialog that chooses the AI model that writes the rules." })}</label>
        <select id="assist-model"></select>
        <span id="assist-note"></span>
        <span id="assist-working" role="status" hidden>${t({ id: "assist.working", defaultMessage: "Working…", description: "Shown in the AI dialog in place of the Create Rules button while the model writes the rules." })}</span>
        <button id="assist-stop" hidden>${t({ id: "assist.stop", defaultMessage: "Stop", description: "Button of the AI dialog, shown while the model works; ends the request before it is answered." })}</button>
        <button id="assist-create" class="primary">${t({ id: "assist.create", defaultMessage: "Create Rules", description: "Main button of the AI dialog; asks the chosen model to write rules for the request typed above it." })}</button>
      </div>
      <p id="assist-missing" hidden></p>
      <div class="line" id="assist-download" hidden>
        <span id="assist-download-says"></span>
        <progress id="assist-progress" max="1" value="0" hidden></progress>
        <button id="assist-cancel" hidden>${t({ id: "assist.download.cancel", defaultMessage: "Cancel", description: "Button of the AI dialog, shown while a model is downloaded; stops the download." })}</button>
        <button id="assist-get">${t({ id: "assist.download.start", defaultMessage: "Download", description: "Button of the AI dialog for a model that is not on the computer yet; starts its download (verb)." })}</button>
      </div>
      <div class="line" id="assist-setup" hidden>
        <span id="assist-setup-says"></span>
        <button id="assist-recheck">${t({ id: "assist.setup.recheck", defaultMessage: "Check Again", description: "Button of the AI dialog beside a model that is not set up; looks again whether the model can be used now." })}</button>
      </div>
      <div class="line" id="assist-kept" hidden>
        <span id="assist-kept-says"></span>
        <button id="assist-delete-no" hidden>${t({ id: "assist.model.delete.no", defaultMessage: "Cancel", description: "Button of the AI dialog, shown while it asks whether to delete a downloaded model; keeps the model." })}</button>
        <button id="assist-delete"></button>
      </div>
      <div id="assist-service" hidden>
        <p id="assist-service-says"></p>
        <div class="line" id="assist-server">
          <label for="assist-address">${t({ id: "assist.service.address", defaultMessage: "Address", description: "Label of the field in the AI assist dialog for the web address of the user's own model server." })}</label>
          <input id="assist-address" type="text" spellcheck="false" autocomplete="off">
        </div>
        <div class="line" id="assist-engine">
          <label for="assist-engine-name">${t({ id: "assist.service.model", defaultMessage: "Its model", description: "Label of the field in the AI assist dialog that names which model of the chosen service or server is asked." })}</label>
          <input id="assist-engine-name" type="text" list="assist-engines" spellcheck="false" autocomplete="off">
          <datalist id="assist-engines"></datalist>
        </div>
        <div class="line" id="assist-key-line">
          <label for="assist-key">${t({ id: "assist.service.key", defaultMessage: "Key", description: "Label of the field in the AI assist dialog for the API key of an AI service: a secret text that gives access, not a keyboard key." })}</label>
          <input id="assist-key" type="password" spellcheck="false" autocomplete="off">
          <span id="assist-key-says"></span>
          <button id="assist-key-page">${t({ id: "assist.service.key.page", defaultMessage: "Get a Key…", description: "Button in the AI assist dialog that opens the service's web page where an API key is made." })}</button>
          <button id="assist-key-forget">${t({ id: "assist.service.key.forget", defaultMessage: "Forget Key", description: "Button in the AI assist dialog that deletes the API key kept for the chosen service." })}</button>
          <button id="assist-key-save">${t({ id: "assist.service.key.save", defaultMessage: "Save Key", description: "Button in the AI assist dialog that keeps the typed API key in the computer's password store." })}</button>
        </div>
      </div>
      <p id="assist-problem" role="alert"></p>
      <section id="assist-preview" aria-label="${t({ id: "assist.preview.aria", defaultMessage: "Proposed rules", description: "Name, for screen readers, of the part of the AI dialog that shows the rules the model wrote and what they do." })}" hidden>
        <ol id="assist-steps"></ol>
        <p id="assist-counts" role="status"></p>
        <div class="names">
          <table>
            <thead><tr>
              <th>${t({ id: "assist.preview.column.name", defaultMessage: "Name", description: "Header of the first column of the table in the AI dialog: the name each item has now." })}</th>
              <th>${t({ id: "assist.preview.column.new_name", defaultMessage: "New name", description: "Header of the second column of the table in the AI dialog: the names the proposed rules would give." })}</th>
            </tr></thead>
            <tbody id="assist-names"></tbody>
          </table>
        </div>
        <details id="assist-config">
          <summary title="${t({ id: "assist.config.tip", defaultMessage: "The same rules as a config file, to keep or to use with the command-line program", description: "Tooltip of the “Config file” label in the AI dialog; the command-line program is the app's companion for a terminal." })}"
            >${t({ id: "assist.config", defaultMessage: "Config file", description: "Label in the AI dialog that opens, when clicked, the proposed rules written as a config file." })}</summary>
          <textarea id="assist-config-text" rows="7" readonly spellcheck="false" aria-label="${t({ id: "assist.config.text.aria", defaultMessage: "The rules as a config file", description: "Name, for screen readers, of the read-only text box of the AI dialog that holds the proposed rules as a config file." })}"></textarea>
          <div class="line">
            <span id="assist-saved" role="status"></span>
            <button id="assist-copy">${t({ id: "shell.dialog.copy", defaultMessage: "Copy", description: "Button of the import/export dialog and of the AI dialog; copies the rules shown in the text box to the clipboard." })}</button>
            <button id="assist-save">${t({ id: "assist.config.save", defaultMessage: "Save…", description: "Button of the AI dialog under the config file; opens the system's save dialog to keep the proposed rules as a file." })}</button>
          </div>
        </details>
      </section>
      <div class="line">
        <span id="assist-replaces"></span>
        <span class="spacer"></span>
        <button id="assist-close">${t({ id: "shell.dialog.close", defaultMessage: "Close", description: "Button that closes a dialog and does nothing more: in the import/export dialog, the About dialog, the update dialog and the AI dialog." })}</button>
        <button id="assist-discard" hidden>${t({ id: "assist.discard", defaultMessage: "Discard", description: "Button of the AI dialog, shown with proposed rules; drops them so that another request can be made." })}</button>
        <button id="assist-take" class="primary" hidden>${t({ id: "assist.take", defaultMessage: "Use These Rules", description: "Main button of the AI dialog once rules are proposed; makes them the rules of the window, in place of those set." })}</button>
      </div>`;
    document.body.append(dialog);
    dialog.querySelector("#assist-working").prepend(shell.busyMark(), " "); // the app's mark at work, as in the loader
    notice = charges(dialog, "assist-charges", "rules");
    $("model").after(notice.button);
    for (const id of ["create", "take", "recheck", "key-page", "key-forget"]) $(id).textContent = cased($(id).textContent);
    $("address").placeholder = "http://localhost:11434/v1";

    $("model").onchange = () => { $("problem").textContent = ""; filled = null; deleting = false; show(); };
    // A model that was downloaded is deleted with two clicks: the first asks.
    $("delete").onclick = remove;
    $("delete-no").onclick = () => { deleting = false; show(); };
    $("key").oninput = $("address").oninput = $("engine-name").oninput = show;
    $("key").onkeydown = (e) => { if (e.key === "Enter" && !$("key-save").disabled) saveService(); };
    $("key-save").onclick = saveService;
    $("key-forget").onclick = () => setService("assist/forget", {});
    $("key-page").onclick = async () => {
      const reply = await api("assist/keys", { model: $("model").value });
      $("problem").textContent = reply.failed ? reply.error : "";
    };
    // The model of a service is set as soon as it is named; a server of the
    // user's own is set with Save, its address and its model together.
    $("engine-name").onchange = () => { if (!chosen()?.service?.own) setService("assist/choose", { name: $("engine-name").value }); };
    $("engine-name").onfocus = offerEngines;
    $("text").oninput = show;
    $("text").onkeydown = (e) => {
      // Return asks; with Shift it starts a new line. Not the Return that ends a composed character.
      if (e.key !== "Enter" || e.shiftKey || e.isComposing || e.keyCode === 229) return;
      e.preventDefault();
      if (!$("create").disabled) create();
    };
    $("create").onclick = create;
    $("stop").onclick = () => api("assist/stop", {});
    $("get").onclick = download;
    // After the user did what a model asks for, such as accepting its terms.
    $("recheck").onclick = async () => { $("problem").textContent = ""; read(await api("assist")); };
    $("cancel").onclick = () => api("assist/stop", {});
    $("discard").onclick = () => { proposal = null; $("problem").textContent = ""; show(); $("text").focus(); };
    $("take").onclick = take;
    $("copy").onclick = () => {
      // As the rules-as-text dialog copies: the clipboard API where the page
      // counts as secure, the selection everywhere else.
      const text = $("config-text");
      const fallback = () => { text.select(); document.execCommand("copy"); };
      text.select();
      if (navigator.clipboard) navigator.clipboard.writeText(text.value).catch(fallback);
      else fallback();
      $("saved").textContent = t({ id: "assist.config.copied", defaultMessage: "Copied.", description: "Shown beside the Copy button of the AI dialog once the config file's text is on the clipboard." });
    };
    $("save").onclick = async () => {
      $("saved").textContent = "";
      const reply = await api("assist/save", { chain: proposal.chain });
      if (reply.failed) $("saved").textContent = reply.error;
      else if (reply.path) $("saved").textContent = t({ id: "assist.config.saved", defaultMessage: "Saved as {path}", description: "Shown beside Save… in the AI dialog once the config file is written; {path} is the file's full path." }, { path: reply.path });
    };
    $("close").onclick = () => dialog.close();
    // Closed, by its button or by Escape: a proposal that was not taken is
    // dropped, and a model that is still working is stopped.
    dialog.addEventListener("close", () => {
      clearTimeout(following);
      if (asking) api("assist/stop", {});
      proposal = null;
      deleting = false;
      closed?.();
      closed = null;
    });
  }

  /**
   * Fills a picker with the models the session lists, and chooses one: the
   * one it had, or else the one the session offers first. The pattern editor
   * fills its picker with it too, so both dialogs list the same models in
   * the same words.
   */
  function fill(picker, state) {
    const models = state.models, was = picker.value;
    // A model that the user can set up is listed, and says how when it is
    // chosen. One that cannot work here is not offered: the line under the picker says why.
    const offered = models.filter((m) => m.state !== "unavailable" || m.fix);
    const entry = (m) => {
      const text = m.state === "needs_download" ? t({ id: "assist.model.needs_download", defaultMessage: "{name} ({size} download)", description: "Choice of the Model dropdown for a model to download first; {name} is its name, {size} the download's size, such as 1.1 GB." }, { name: m.name, size: m.download })
        : m.state === "unavailable" || (m.state === "needs_key" && m.service?.own) ? t({ id: "assist.model.needs_setup", defaultMessage: "{name} (not set up)", description: "Choice of the Model dropdown for a model that must be set up before it can be used; {name} is the model's name." }, { name: m.name })
        : m.state === "needs_key" ? t({ id: "assist.model.needs_key", defaultMessage: "{name} (needs a key)", description: "Entry of the model list in the AI assist dialog for a service whose API key is not set yet; {name} is the model's name." }, { name: m.name }) : m.name;
      const option = el("option", "", text);
      option.value = m.id;
      return option;
    };
    // The models on this computer first, then the services on the internet,
    // under a heading that says what they need.
    const here = offered.filter((m) => !m.service), away = offered.filter((m) => m.service);
    const group = (label, of) => {
      const g = el("optgroup");
      g.label = label;
      g.append(...of.map(entry));
      return g;
    };
    picker.replaceChildren(...(away.length ? [
      ...(here.length ? [group(t({ id: "assist.model.group.local", defaultMessage: "On this computer", description: "Heading of the group of models that run on the user's computer, in the model list of the AI assist dialog." }), here)] : []),
      group(t({ id: "assist.model.group.services", defaultMessage: "With a key of your own", description: "Heading of the group of models that run at a service on the internet and need the user's API key, in the model list of the AI assist dialog." }), away),
    ] : here.map(entry)));
    picker.value = offered.some((m) => m.id === was) ? was : state.model;
    if (!picker.value && offered.length) picker.value = offered[0].id;
  }

  /** Where the request and the names go, for a service that is ready: said each time it is chosen. */
  const sends = (model) => (model?.service && model.state === "ready"
    ? [t({ id: "assist.service.sends", defaultMessage: "The request and up to {n} names are sent to {host}.", description: "Note beside the model list of the AI dialog when an internet service is chosen; {n} is how many file names are sent at most, {host} the service's host name." }, { n: model.service.names, host: model.service.host }),
      model.service.trains ? t({ id: "assist.service.trains", defaultMessage: "What is sent without paying may be used to improve its models.", description: "Warning in the AI assist dialog about a service whose free tier may use what is sent to train its models." }) : ""].join(" ").trim()
    : "");

  /** Takes what the session says of the models, and of a download under way. */
  function read(state) {
    models = state.models;
    saves = !!state.saves;
    fill($("model"), state);
    const missing = models.filter((m) => m.state === "unavailable" && !m.fix && m.why);
    $("missing").textContent = missing.map((m) => t({ id: "assist.model.missing", defaultMessage: "{name} is not offered: {why}", description: "Line under the Model dropdown of the AI dialog for a model that cannot work here; {name} is its name, {why} the reason." }, { name: m.name, why: m.why })).join(" ");
    $("missing").hidden = !missing.length;
    install = state.install;
    if (install && !install.running) {
      // It ended: how, is said once. A model that arrived is ready in the picker.
      if (install.error) $("problem").textContent = install.error;
      install = null;
    }
    show();
    clearTimeout(following);
    if (install?.running && dialog.open) following = setTimeout(async () => read(await api("assist")), 400);
  }

  /** Shows what the state allows: to ask, to download first, or to take a proposal. */
  function show() {
    const model = chosen();
    const downloading = !!install?.running;
    const needs = model?.state === "needs_download";
    const service = model?.service;
    // A service that is ready says where the names go, each time it is chosen.
    $("note").textContent = service
      ? sends(model)
      : model?.note || ($("model").options.length ? "" : t({ id: "assist.model.none", defaultMessage: "No model can be used on this computer.", description: "Shown beside the empty Model dropdown of the AI dialog when no AI model can work on this computer." }));
    notice.show(model);
    $("model").disabled = asking || downloading || setting;
    showService(model);

    $("download").hidden = !needs && !downloading;
    if (downloading) {
      const of = models.find((m) => m.id === install.provider);
      const sizes = { done: size(install.done), total: size(install.total) };
      $("download-says").textContent = of?.name ? t({ id: "assist.download.progress", defaultMessage: "Downloading {name}: {done} of {total}", description: "Progress of a download in the AI dialog; {name} is the model's name, {done} and {total} are sizes such as 410 MB." }, { name: of.name, ...sizes })
        : t({ id: "assist.download.progress.unnamed", defaultMessage: "Downloading the model: {done} of {total}", description: "Progress of a download in the AI dialog when the model's name is not known; {done} and {total} are sizes such as 410 MB." }, sizes);
      $("progress").value = install.total ? install.done / install.total : 0;
    } else if (needs) {
      $("download-says").textContent = [
        t({ id: "assist.download.notice.absent", defaultMessage: "{name} is not on this computer yet.", description: "First sentence of the AI dialog's notice for a model that must be downloaded first; {name} is the model's name." }, { name: model.name }),
        model.from?.length
          ? t({ id: "assist.download.notice.source", defaultMessage: "It is a {size} download from {from}, made once and kept in this app's own folder.", description: "Second sentence of the AI dialog's notice for a model not yet downloaded; {size} is its size, {from} the servers' internet names." }, { size: model.download, from: list(model.from) })
          : t({ id: "assist.download.notice.publisher", defaultMessage: "It is a {size} download from its publisher, made once and kept in this app's own folder.", description: "Second sentence of the AI dialog's notice for a model not yet downloaded, source unknown; {size} is a size such as 1.1 GB." }, { size: model.download }),
        t({ id: "assist.download.notice.consent", defaultMessage: "Nothing is fetched until you choose Download.", description: "Last sentence of the AI dialog's notice for a model not yet downloaded; Download is the name of the button beside it." }),
      ].join(" ");
    }
    $("progress").hidden = $("cancel").hidden = !downloading;
    $("get").hidden = downloading;
    // A model that was downloaded says what it takes on the disk, and can be deleted from it.
    $("kept").hidden = !model?.kept || downloading;
    if (model?.kept) {
      $("kept-says").textContent = deleting
        ? t({ id: "assist.model.delete.ask", defaultMessage: "Delete {name} from this computer? It can be downloaded again.", description: "Question of the AI dialog after a click on Delete Model…, beside the buttons Cancel and Delete; {name} is the model's name." }, { name: model.name })
        : t({ id: "assist.model.kept", defaultMessage: "{name} takes {size} on this computer.", description: "Line of the AI dialog for a chosen model that was downloaded, beside the Delete Model… button; {name} is the model's name, {size} its size on the disk, such as 1.1 GB." }, { name: model.name, size: model.kept });
      $("delete").textContent = cased(deleting
        ? t({ id: "assist.model.delete.yes", defaultMessage: "Delete", description: "Button of the AI dialog that confirms the question whether to delete a downloaded model; deletes the model's file from the computer." })
        : t({ id: "assist.model.delete", defaultMessage: "Delete Model…", description: "Button of the AI dialog beside a chosen model that was downloaded; asks whether to delete the model's file from the computer." }));
      $("delete-no").hidden = !deleting;
      $("delete").disabled = $("delete-no").disabled = asking;
    }
    const setup = !downloading && model?.state === "unavailable";
    $("setup").hidden = !setup;
    if (setup) $("setup-says").textContent = `${t({ id: "assist.setup.notice", defaultMessage: "{name} is not set up on this computer.", description: "First sentence of the AI dialog's notice for a model that needs setting up; {name} is the model's name." }, { name: model.name })} ${model.why} ${model.fix}`;

    // Never send names to the saved address while the fields show a different server.
    const edited = service?.own && (serverChanged(service) || $("engine-name").value.trim() !== service.model || $("key").value.trim());
    $("create").disabled = !!edited || asking || downloading || setting || !model || model.state !== "ready" || !$("text").value.trim();
    $("create").hidden = asking;
    $("working").hidden = $("stop").hidden = !asking;

    $("preview").hidden = !proposal;
    $("save").hidden = !saves;
    $("discard").hidden = $("take").hidden = !proposal;
    $("take").disabled = asking || !proposal;
    $("replaces").textContent = proposal?.replaces ? plural(proposal.replaces,
      { id: "assist.replaces.one", defaultMessage: "Using them replaces the {n} rule set now.", description: "Singular of the warning at the foot of the AI dialog: the proposed rules take the place of the one in use; {n} is 1." },
      { id: "assist.replaces.many", defaultMessage: "Using them replaces the {n} rules set now.", description: "Plural of the warning at the foot of the AI dialog: the proposed rules take the place of those in use; {n} counts them." }) : "";
  }

  function serverChanged(service) {
    return $("address").value.trim().replace(/\/+$/, "") !== (service.address || "");
  }

  /** Shows what a service on the internet needs: a key, and which of its models to ask. */
  function showService(model) {
    const service = model?.service;
    $("service").hidden = !service;
    if (!service) return;
    const own = !!service.own;
    const says = [];
    if (own) {
      says.push(t({ id: "assist.service.own.intro", defaultMessage: "A server you name that speaks the OpenAI protocol, such as Ollama or LM Studio. The request and up to {n} names of this folder are sent to it.", description: "Explanation in the AI dialog for the model choice that asks a server the user sets up; {n} is how many file names are sent at most." }, { n: service.names }));
    } else if (!service.key) {
      says.push(t({ id: "assist.service.intro", defaultMessage: "{name} answers with a key of your own. With it, the request and up to {n} names of this folder are sent to {host}.", description: "Explanation in the AI dialog for a service that needs an API key; {name} is the model, {n} the most file names sent, {host} the service's host name." }, { name: model.name, n: service.names, host: service.host }));
      if (service.free) says.push(t({ id: "assist.service.free", defaultMessage: "It can be used without paying, within limits.", description: "Sentence in the AI assist dialog about a service that has a free tier; it follows the sentence that names the service." }));
      if (service.trains) says.push(t({ id: "assist.service.trains", defaultMessage: "What is sent without paying may be used to improve its models.", description: "Warning in the AI assist dialog about a service whose free tier may use what is sent to train its models." }));
      if (service.keys_at && !service.opens) says.push(t({ id: "assist.service.key.where", defaultMessage: "A key is made at {address}.", description: "Sentence in the AI assist dialog saying where the user gets an API key for the chosen service; {address} is a web address." }, { address: service.keys_at }));
      says.push(t({ id: "assist.service.key.store", defaultMessage: "The key is kept in this computer's password store, not in this app's files.", description: "Sentence in the AI assist dialog saying where a typed API key will be stored." }));
    }
    $("service-says").textContent = says.join(" ");
    $("service-says").hidden = !says.length;

    // The fields show what is set, until the user writes in them.
    if (filled !== model.id) {
      filled = model.id;
      $("address").value = service.address || "";
      $("engine-name").value = service.model || "";
      $("key").value = "";
    }
    const key = own && serverChanged(service) ? "" : service.key;
    const kept = key === "kept";
    $("server").hidden = !own;
    $("engine").hidden = !own && !service.key;
    $("engine-name").placeholder = service.default || "";
    $("key").hidden = !own && !!service.key;
    $("key").placeholder = own ? t({ id: "assist.service.key.hint", defaultMessage: "Only if the server asks for one", description: "Placeholder of the key field in the AI assist dialog for the user's own server: a key is typed only if that server needs one." }) : "";
    $("key-says").textContent = kept ? t({ id: "assist.service.key.kept", defaultMessage: "Its key is kept in this computer's password store.", description: "Note beside the key field of the AI assist dialog when the API key of the chosen service is already saved." })
      : key ? t({ id: "assist.service.key.variable", defaultMessage: "Its key is the one of {variable}.", description: "Note beside the key field of the AI assist dialog when the API key comes from an environment variable; {variable} is the variable's name." }, { variable: service.variable }) : "";
    $("key-page").hidden = !service.opens || !!service.key;
    $("key-forget").hidden = !kept;
    $("key-save").hidden = !own && !!service.key;
    $("key-save").textContent = own
      ? t({ id: "assist.service.save", defaultMessage: "Save", description: "Button of the AI dialog for a server of the user's own; saves the server's address and model, and its key if one is typed." })
      : cased(t({ id: "assist.service.key.save", defaultMessage: "Save Key", description: "Button in the AI assist dialog that keeps the typed API key in the computer's password store." }));
    $("key-save").disabled = setting || asking || (own ? !$("address").value.trim() || !$("engine-name").value.trim() : !$("key").value.trim());
    for (const id of ["address", "engine-name", "key", "key-forget"]) $(id).disabled = setting || asking;
  }

  /** Deletes the chosen model from this computer, once the user said yes: it is a download again then. */
  async function remove() {
    if (!deleting) {
      deleting = true;
      show();
      return;
    }
    deleting = false;
    $("problem").textContent = "";
    const reply = await api("assist/remove", { model: $("model").value });
    if (reply.failed) $("problem").textContent = reply.error;
    read(reply.failed ? await api("assist") : reply);
  }

  /** Saves a key, or a server of the user's own: its address, its model and its key in one request, which saves all of them or none. */
  async function saveService() {
    const model = chosen();
    if (!model?.service) return;
    let reply;
    setting = true;
    $("problem").textContent = "";
    show();
    try {
      reply = model.service.own
        ? await api("assist/server", { model: model.id, name: $("engine-name").value, address: $("address").value, key: $("key").value })
        : await api("assist/key", { model: model.id, key: $("key").value });
    } catch (e) {
      reply = { failed: true, error: t({ id: "assist.problem.no_answer", defaultMessage: "The request did not get through.", description: "Shown in the AI dialog when a request to the app itself gets no answer at all." }) };
    }
    setting = false;
    if (reply?.failed) {
      $("problem").textContent = reply.error;
      show();
      return;
    }
    filled = null;
    delete listed[model.id];
    read(reply);
  }

  /** Changes something of the chosen service, and shows what it is then. */
  async function setService(path, what) {
    const id = $("model").value;
    $("problem").textContent = "";
    const reply = await api(path, { model: id, ...what });
    if (reply.failed) $("problem").textContent = reply.error;
    filled = null;
    delete listed[id];
    read(reply.failed ? await api("assist") : reply);
  }

  /** Offers the models of the chosen service under the field that names one. It asks the service once. */
  async function offerEngines() {
    const model = chosen();
    if (!model?.service || model.state !== "ready" || (model.service.own && serverChanged(model.service))) return;
    if (!listed[model.id]) {
      listed[model.id] = [];
      const reply = await api("assist/models", { model: model.id });
      if (!reply.failed) listed[model.id] = reply.models || [];
    }
    if (chosen()?.id !== model.id) return;
    $("engines").replaceChildren(...listed[model.id].map((name) => {
      const option = el("option");
      option.value = name;
      return option;
    }));
  }

  const list = (hosts) => hosts.reduce((a, b) => t({ id: "assist.download.notice.hosts", defaultMessage: "{a} and {b}", description: "Joins the internet names of two servers for the download notice of the AI dialog, as in “example.com and example.org”; {a}, {b} are the names." }, { a, b }));
  // Sizes as the session writes them: thousands, not 1024s.
  const size = (bytes) => (bytes >= 1e9 ? `${(bytes / 1e9).toFixed(1)} GB` : `${Math.round(bytes / 1e6)} MB`);

  async function download() {
    $("problem").textContent = "";
    const reply = await api("assist/install", { model: $("model").value });
    if (reply.failed) $("problem").textContent = reply.error;
    read(await api("assist"));
  }

  async function create() {
    asking = true;
    $("problem").textContent = "";
    show();
    let reply;
    try {
      reply = await api("assist/suggest", { text: $("text").value, model: $("model").value });
    } catch (e) {
      reply = { failed: true, error: t({ id: "assist.problem.no_answer", defaultMessage: "The request did not get through.", description: "Shown in the AI dialog when a request to the app itself gets no answer at all." }) };
    }
    asking = false;
    if (!dialog.open) return; // closed meanwhile: nothing to show it in
    if (reply.failed) $("problem").textContent = reply.error;
    else propose(reply);
    show();
  }

  /**
   * Shows a proposal: its rules in plain words and in order, the names under
   * them, and the config file, closed until it is asked for.
   */
  function propose(got) {
    proposal = got;
    $("steps").replaceChildren(...got.rules.map((rule) => {
      const li = el("li", "", rule.says);
      // A rule that does nothing here is worth a second look.
      if (!rule.changes && got.total) li.append(el("span", "idle", ` ${t({ id: "assist.preview.rule.idle", defaultMessage: "It changes none of these names.", description: "Added after a proposed rule in the AI dialog when that rule changes none of the names tried; “It” is the rule." })}`));
      return li;
    }));
    $("config-text").value = got.config;
    $("config").open = false;
    $("saved").textContent = "";
    const some = { changes: got.changes };
    const says = [got.all
      ? got.changes
        ? plural(got.total,
          { id: "assist.preview.changes.one", defaultMessage: "Changes {changes} of {n} name", description: "Singular of the summary's start under the proposed rules in the AI dialog, for one name tried; {changes} is how many change, {n} is 1." },
          { id: "assist.preview.changes.many", defaultMessage: "Changes {changes} of {n} names", description: "Plural of the summary's start under the proposed rules in the AI dialog; {changes} is how many names change, {n} how many were tried." }, some)
        : plural(got.total,
          { id: "assist.preview.unchanged.one", defaultMessage: "Changes none of {n} name", description: "Singular of the summary's start under the proposed rules in the AI dialog when the one name tried does not change; {n} is 1." },
          { id: "assist.preview.unchanged.many", defaultMessage: "Changes none of {n} names", description: "Plural of the summary's start under the proposed rules in the AI dialog when no name changes; {n} is how many names were tried." })
      : got.changes
        ? plural(got.total,
          { id: "assist.preview.selected.changes.one", defaultMessage: "Changes {changes} of {n} selected name", description: "Singular of the summary's start in the AI dialog when one selected item is tried; {changes} counts the names that change, {n} is 1." },
          { id: "assist.preview.selected.changes.many", defaultMessage: "Changes {changes} of {n} selected names", description: "Plural of the summary's start in the AI dialog when only selected items are tried; {changes} counts the names that change, {n} those tried." }, some)
        : plural(got.total,
          { id: "assist.preview.selected.unchanged.one", defaultMessage: "Changes none of {n} selected name", description: "Singular of the summary's start in the AI dialog when the one selected item's name does not change; {n} is 1." },
          { id: "assist.preview.selected.unchanged.many", defaultMessage: "Changes none of {n} selected names", description: "Plural of the summary's start in the AI dialog when none of the selected items' names changes; {n} counts the names tried." })];
    if (got.all) says.push(t({ id: "assist.preview.all", defaultMessage: "nothing is selected, so this is every item", description: "Part of the summary under the proposed rules, after “Changes … of … names” and “ · ”; it starts in lower case." }));
    if (got.conflicts) says.push(`⚠︎ ${plural(got.conflicts,
      { id: "assist.preview.conflicts.one", defaultMessage: "{n} conflict", description: "Singular of “{n} conflicts”: the count of items whose new name has a problem, after a ⚠︎ sign, in the summary of the AI dialog; {n} is 1." },
      { id: "assist.preview.conflicts.many", defaultMessage: "{n} conflicts", description: "Plural of “{n} conflict”: the count of items whose new name has a problem, after a ⚠︎ sign, in the summary of the AI dialog; {n} is that number." })}`);
    if (got.truncated) says.push(t({ id: "assist.preview.truncated", defaultMessage: "the first {n} are listed", description: "Part of the summary under the proposed rules, after “ · ”; {n} is how many names the table lists, 200 at most." }, { n: got.names.length }));
    if (got.attempts > 1) says.push(t({ id: "assist.preview.corrected", defaultMessage: "the model corrected its first answer", description: "Part of the summary under the proposed rules, after “ · ”; the model's first rules had errors and it wrote them again." }));
    $("counts").textContent = says.join(" · ");
    $("counts").classList.toggle("bad", !!got.conflicts);
    $("names").replaceChildren(...got.names.map((name) => {
      const row = el("tr", name.problem ? "bad" : name.from === name.to ? "same" : "");
      const from = el("td", "", name.from), to = el("td", "", name.to);
      if (name.dir) from.prepend(el("span", "dir", `${name.dir}/`));
      if (name.problem) to.title = name.problem;
      row.append(from, to);
      return row;
    }));
    if (!got.names.length) {
      const row = el("tr"), none = el("td", "empty", t({ id: "assist.preview.empty", defaultMessage: "This folder has no items to try the rules on.", description: "Shown in the table of names of the AI dialog when the folder on show is empty." }));
      none.colSpan = 2;
      row.append(none);
      $("names").append(row);
    }
  }

  async function take() {
    const reply = await api("import", { text: proposal.chain });
    if (reply.failed) {
      $("problem").textContent = (reply.problems || [{ message: reply.error }]).map((p) => p.message).join(" ");
      return;
    }
    dialog.close();
    taken(reply);
  }

  /**
   * Opens the dialog. onTake gets the new state when a proposal is taken.
   * Another dialog opens it over itself to have a model set up: it names
   * the model to show, and what to call once this dialog is put away.
   */
  async function open(onTake, more = {}) {
    if (!dialog) build();
    if (dialog.open) return;
    taken = onTake;
    closed = more.closed;
    proposal = null;
    filled = null;
    $("problem").textContent = "";
    const state = await api("assist");
    dialog.showModal();
    read(state);
    // The model that was asked for, or the one asked last, here or in the
    // pattern editor: not the one this dialog showed last.
    const first = more.model || state.model;
    if (first !== $("model").value && [...$("model").options].some((o) => o.value === first)) {
      $("model").value = first;
      show();
    }
    $("text").focus();
    $("text").select();
  }

  return { open, fill, sends, charges };
})();
