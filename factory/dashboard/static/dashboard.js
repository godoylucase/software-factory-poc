// Rereads the section "runs" from its data-src (the list from "/runs", or the
// detail of an issue) when the Dashboard says it changed: it listens to the
// Server-Sent Events of its data-events, and rereads on every event and once
// on every connection, the first one and each one the browser makes again
// after it lost the Dashboard. The button "github-refresh" forces the query
// to GitHub with a POST to its data-refresh-src (the list's is
// "/github/refresh"), which answers the section too. A button "copy" copies
// its data-copy, the command of the next step.
// Without a build step: plain JavaScript that the browser runs as is.
(() => {
  const list = document.getElementById("runs");
  if (!list) return;
  const src = list.dataset.src || "/runs";
  const refreshSrc = list.dataset.refreshSrc || "/github/refresh";

  // The selector of the worktree of the detail opens the detail of the issue
  // in the worktree the HumanEngineer chose: its value is that page.
  list.addEventListener("change", (e) => {
    const select = e.target.closest("select.worktree-select");
    if (!select) return;
    window.location.assign(select.value);
  });
  list.addEventListener("click", async (e) => {
    const button = e.target.closest("button.copy");
    if (!button) return;
    try {
      await navigator.clipboard.writeText(button.dataset.copy);
      button.textContent = "copiado";
    } catch {
      button.textContent = "no se pudo copiar";
    }
  });

  const load = async (path, method) => {
    try {
      const resp = await fetch(path, { method, cache: "no-store" });
      if (resp.ok) {
        // The passes between agents the HumanEngineer opened stay open.
        const open = new Set(
          [...list.querySelectorAll("details[data-key][open]")].map((d) => d.dataset.key),
        );
        list.innerHTML = await resp.text();
        for (const d of list.querySelectorAll("details[data-key]")) {
          if (open.has(d.dataset.key)) d.open = true;
        }
      }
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
  // One read at a time: an event that comes while one goes on asks for one
  // more read after it, which may not have seen the change.
  let reading = false;
  let again = false;
  const reread = async () => {
    if (reading) {
      again = true;
      return;
    }
    reading = true;
    try {
      do {
        again = false;
        await query(src, "GET");
      } while (again);
    } finally {
      reading = false;
    }
  };
  if (list.dataset.events) {
    const events = new EventSource(list.dataset.events);
    events.addEventListener("open", reread);
    events.addEventListener("runs", reread);
    events.addEventListener("detail", reread);
  }
  const button = document.getElementById("github-refresh");
  if (!button) return;
  button.addEventListener("click", async () => {
    button.disabled = true;
    await query(refreshSrc, "POST");
    button.disabled = false;
  });
})();
