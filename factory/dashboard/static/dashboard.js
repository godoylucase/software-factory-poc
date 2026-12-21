// Rereads the section "runs" from its data-src (the list from "/runs", or the
// detail of an issue) when the Dashboard says it changed: it listens to the
// Server-Sent Events of its data-events with events.js, and updates it in
// place with ui.js; the page loads both before it. The button
// "github-refresh" forces the query to GitHub with a POST to its
// data-refresh-src (the list's is "/github/refresh"), which answers the
// section too. In the list, the tiles filter the Runs by state and "search"
// by text; both last while the tab is open.
// Without a build step: plain JavaScript that the browser runs as is.
(() => {
  const list = document.getElementById("runs");
  if (!list) return;
  const src = list.dataset.src || "/runs";
  const refreshSrc = list.dataset.refreshSrc || "/github/refresh";
  const ui = window.dashboardUI;
  const rows = () => [...list.querySelectorAll("tr[data-issue]")];

  // The selector of the worktree of the detail opens the detail of the issue
  // in the worktree the HumanEngineer chose: its value is that page.
  list.addEventListener("change", (e) => {
    const select = e.target.closest("select.worktree-select");
    if (select) window.location.assign(select.value);
    if (e.target.id === "show-operations") {
      sessionStorage.setItem("operations", e.target.checked ? "on" : "off");
      showOperations();
    }
  });
  const showOperations = () => {
    const box = document.getElementById("show-operations");
    if (!box) return;
    const on = sessionStorage.getItem("operations") !== "off";
    box.checked = on;
    list.classList.toggle("hide-operations", !on);
  };

  // The filter of the list.
  const search = document.getElementById("search");
  const noMatch = document.getElementById("no-match");
  let chosen = search ? sessionStorage.getItem("filter") || "" : "";
  if (search) search.value = sessionStorage.getItem("search") || "";
  const plain = (s) => s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
  const filter = () => {
    if (!search) return;
    const words = plain(search.value).split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const row of rows()) {
      const text = plain(row.textContent);
      row.hidden = (chosen !== "" && row.dataset.group !== chosen) || !words.every((w) => text.includes(w));
      if (!row.hidden) shown++;
    }
    for (const tile of list.querySelectorAll(".tile")) {
      tile.setAttribute("aria-pressed", String(tile.dataset.filter === chosen));
    }
    const nothing = rows().length > 0 && shown === 0;
    noMatch.hidden = !nothing;
    list.querySelector(".panel")?.toggleAttribute("hidden", nothing);
    // The tab says how many Runs need the HumanEngineer.
    const waiting = Number(list.querySelector('.tile[data-filter="attention"]')?.dataset.count || 0);
    document.title = `${waiting ? `(${waiting}) ` : ""}factory · Dashboard`;
  };
  const choose = (group, text) => {
    chosen = group;
    search.value = text;
    sessionStorage.setItem("filter", chosen);
    sessionStorage.setItem("search", text);
    filter();
  };
  if (search) {
    list.addEventListener("click", (e) => {
      const tile = e.target.closest(".tile");
      if (tile) choose(tile.dataset.filter === chosen ? "" : tile.dataset.filter, search.value);
    });
    search.addEventListener("input", () => choose(chosen, search.value));
    document.getElementById("clear-filters").addEventListener("click", () => choose("", ""));
    // «/» goes to the search, Escape clears it, and the arrows go through the
    // Runs.
    document.addEventListener("keydown", (e) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "/" && document.activeElement !== search) {
        e.preventDefault();
        search.select();
      } else if (e.key === "Escape" && document.activeElement === search) {
        choose(chosen, "");
        search.blur();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        const links = rows().filter((r) => !r.hidden).map((r) => r.querySelector("a"));
        const at = links.indexOf(document.activeElement);
        if (at < 0 && document.activeElement !== search && document.activeElement !== document.body) return;
        const to = at + (e.key === "ArrowDown" ? 1 : -1);
        if (to >= links.length) return;
        e.preventDefault();
        if (to < 0) search.select();
        else links[to].focus();
      }
    });
  }

  // show puts html in the section, and marks the Runs whose event changed.
  const show = (html) => {
    const before = new Map(rows().map((r) => [r, r.querySelector(".event")?.title]));
    const tops = new Map(rows().map((r) => [r, r.getBoundingClientRect().top]));
    ui.update(list, html);
    showOperations();
    filter();
    // When Runs appear or go away the whole list changes: only a list with
    // the same Runs shows how they moved.
    const same = rows().length === before.size && rows().every((r) => before.has(r));
    if (same) ui.glide(rows(), tops);
    for (const row of rows()) {
      if (before.has(row) && before.get(row) !== row.querySelector(".event")?.title && !ui.still.matches) {
        row.animate([{ backgroundColor: "rgb(192 244 107 / .16)" }, { backgroundColor: "transparent" }], { duration: 1600 });
      }
    }
  };
  showOperations();
  filter();
  // On a phone the tile of a filter kept from before can be off the screen.
  list.querySelector('.tile[aria-pressed="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });

  const load = async (path, method) => {
    try {
      const resp = await fetch(path, { method, cache: "no-store" });
      if (resp.ok) show(await resp.text());
    } catch {
      // The Dashboard stopped: the page keeps the last list it had.
    }
  };
  // Never more than one query at a time: the reads and the POST of the
  // button go one after the other, each once the one before it came back,
  // so a slow answer does not pile up queries behind it and an older answer
  // never replaces a newer one. load never fails, so the chain goes on.
  let last = Promise.resolve();
  const query = (path, method) => {
    last = last.then(() => load(path, method));
    return last;
  };
  if (list.dataset.events) {
    window.dashboardEvents.listen(list.dataset.events, ["runs", "detail"], () => query(src, "GET"));
  }
  const button = document.getElementById("github-refresh");
  if (!button) return;
  button.addEventListener("click", async () => {
    button.disabled = true;
    await query(refreshSrc, "POST");
    button.disabled = false;
  });
})();
