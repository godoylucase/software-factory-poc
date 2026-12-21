// What every page of the Dashboard shares, as window.dashboardUI: the times
// that count by themselves, the buttons that copy, and morph, which updates a
// part of the page in place. Every script of the pages loads after it.
// Without a build step: plain JavaScript that the browser runs as is.
(() => {
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const relative = new Intl.RelativeTimeFormat("es", { numeric: "auto" });

  // ago says how long ago date was: «hace 3 minutos».
  const ago = (date) => {
    const s = Math.round((date - Date.now()) / 1000);
    if (s > -5) return "recién";
    for (const [unit, size] of [["day", 86400], ["hour", 3600], ["minute", 60]]) {
      if (-s >= size) return relative.format(Math.trunc(s / size), unit);
    }
    return relative.format(s, "second");
  };

  // elapsed writes seconds as the server writes a duration.
  const elapsed = (seconds) => {
    const s = Math.max(0, Math.floor(seconds));
    const two = (n) => String(n).padStart(2, "0");
    if (s < 60) return `${s}s`;
    if (s < 3600) return `${Math.floor(s / 60)}m ${two(s % 60)}s`;
    return `${Math.floor(s / 3600)}h ${two(Math.floor((s % 3600) / 60))}m ${two(s % 60)}s`;
  };

  const write = (node, text) => {
    if (node.textContent !== text) node.textContent = text;
  };

  // tick writes the times again. Without JavaScript the page shows the exact
  // ones; with it, those stay in the title.
  const tick = () => {
    for (const t of document.querySelectorAll("time[datetime]")) write(t, ago(new Date(t.dateTime)));
    for (const d of document.querySelectorAll("[data-since]")) {
      write(d, elapsed((Date.now() - new Date(d.dataset.since)) / 1000));
    }
    for (const g of document.querySelectorAll("[data-fetched]")) {
      const date = new Date(g.dataset.fetched);
      g.title = date.toLocaleString("es");
      write(g, `GitHub actualizado ${ago(date)}`);
    }
  };
  const loop = () => {
    if (!document.hidden) tick();
    setTimeout(loop, 1000);
  };
  loop();
  document.addEventListener("visibilitychange", tick);

  document.addEventListener("click", async (e) => {
    const button = e.target.closest("button.copy");
    if (!button) return;
    let text = "Copiado";
    try {
      await navigator.clipboard.writeText(button.dataset.copy);
    } catch {
      text = "No se pudo copiar";
    }
    button.textContent = text;
    setTimeout(() => (button.textContent = "Copiar"), 1800);
  });

  // keyOf names a node across two versions of the page, if it has a name.
  const keyOf = (n) => {
    if (n.nodeType !== Node.ELEMENT_NODE) return "";
    const key = n.id || n.dataset.key || n.dataset.issue || n.dataset.ticket || n.dataset.filter;
    return key ? `${n.nodeName} ${key}` : "";
  };

  const morphNode = (old, next) => {
    if (old.nodeType !== Node.ELEMENT_NODE) {
      if (old.data !== next.data) old.data = next.data;
      return;
    }
    for (const { name } of [...old.attributes]) {
      // What the HumanEngineer opened stays open.
      if (!next.hasAttribute(name) && !(name === "open" && old.nodeName === "DETAILS")) old.removeAttribute(name);
    }
    for (const { name, value } of next.attributes) {
      if (old.getAttribute(name) !== value) old.setAttribute(name, value);
    }
    // The switches are of the HumanEngineer, not of the server.
    if (old.nodeName !== "INPUT") morph(old, next);
  };

  // morph makes the children of old the ones of next, keeping the nodes that
  // are still there. So a refresh does not lose the focus, the selection, the
  // scroll nor the animations, and only what changed moves.
  const morph = (old, next) => {
    const named = new Map();
    for (const c of old.childNodes) if (keyOf(c)) named.set(keyOf(c), c);
    let at = old.firstChild;
    for (const n of [...next.childNodes]) {
      const key = keyOf(n);
      let same = key ? named.get(key) : at;
      if (!key) {
        while (same && (keyOf(same) || same.nodeName !== n.nodeName)) same = same.nextSibling;
      }
      if (!same) {
        old.insertBefore(n, at);
        continue;
      }
      if (same === at) at = at.nextSibling;
      else old.insertBefore(same, at);
      named.delete(key);
      morphNode(same, n);
    }
    while (at) {
      const gone = at;
      at = at.nextSibling;
      gone.remove();
    }
  };

  window.dashboardUI = {
    // update puts html in box in place, with its times written.
    update(box, html) {
      const next = document.createElement("template");
      next.innerHTML = html;
      morph(box, next.content);
      tick();
    },
    // glide moves the rows from where they were, in tops, to where they are.
    glide(rows, tops) {
      if (still.matches) return;
      for (const row of rows) {
        const before = tops.get(row);
        const dy = before === undefined ? 0 : before - row.getBoundingClientRect().top;
        if (Math.abs(dy) > 1) {
          row.animate([{ transform: `translateY(${dy}px)`, backgroundColor: "#1b1b20" }, { transform: "none", backgroundColor: "#1b1b20" }], { duration: 260, easing: "cubic-bezier(.2,.8,.2,1)" });
        }
      }
    },
    still,
  };
})();
