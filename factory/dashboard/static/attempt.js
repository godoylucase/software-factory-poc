// The page of an Attempt: its tabs, and the transcript, which it reads from
// the data-src of "transcript" in pieces from an offset and adds at its end.
// It reads what is new when the Dashboard says the transcript changed: it
// listens to the Server-Sent Events of the data-events of "transcript" with
// events.js, which the page loads before it, so the transcript completes
// itself while the Attempt runs. The answer says in X-Transcript-Next where
// the next read starts. The switch "show-thinking" shows the thinking of the
// model, hidden at first. The address keeps the open tab.
// Without a build step: plain JavaScript that the browser runs as is.
(() => {
  const tabs = [...document.querySelectorAll("nav.tabs button[data-tab]")];
  const open = (name) => {
    for (const b of tabs) {
      const on = b.dataset.tab === name;
      b.setAttribute("aria-selected", String(on));
      b.tabIndex = on ? 0 : -1;
    }
    for (const s of document.querySelectorAll("section.tab")) s.hidden = s.dataset.tab !== name;
  };
  for (const [i, button] of tabs.entries()) {
    button.addEventListener("click", () => {
      open(button.dataset.tab);
      // The address keeps the tab, so a reload opens the same one.
      history.replaceState(null, "", `#${button.dataset.tab}`);
    });
    button.addEventListener("keydown", (e) => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (!step) return;
      const to = tabs[(i + step + tabs.length) % tabs.length];
      to.focus();
      to.click();
    });
  }
  const asked = tabs.find((b) => `#${b.dataset.tab}` === location.hash);
  if (asked) open(asked.dataset.tab);

  const box = document.getElementById("transcript");
  if (!box) return;
  const thinking = document.getElementById("show-thinking");
  if (thinking) {
    thinking.addEventListener("change", () => box.classList.toggle("show-thinking", thinking.checked));
  }

  // A result whose tool came in an earlier piece goes into that tool.
  const attach = () => {
    for (const result of box.querySelectorAll('details[data-kind="result"] .tool-result[data-tool-id]')) {
      const tool = [...box.querySelectorAll('details[data-kind="tool"]')].find(
        (d) => d.dataset.toolId === result.dataset.toolId,
      );
      if (!tool) continue;
      const orphan = result.closest("details");
      tool.append(result);
      orphan.remove();
    }
  };

  // At the end of the page, the page follows what is new; if the
  // HumanEngineer went up to read, it stays there and offers to go back.
  const toEnd = document.getElementById("to-end");
  const page = document.documentElement;
  const atEnd = () => page.scrollHeight - page.scrollTop - page.clientHeight < 120;
  const goToEnd = () => page.scrollTo({ top: page.scrollHeight });
  toEnd.addEventListener("click", goToEnd);
  const offer = () => (toEnd.hidden = atEnd());
  addEventListener("scroll", offer, { passive: true });

  let from = 0;
  const read = async () => {
    try {
      // Piece after piece until there is nothing new: the page answers
      // between them.
      for (;;) {
        const url = new URL(box.dataset.src, location.href);
        url.searchParams.set("from", String(from));
        const resp = await fetch(url, { cache: "no-store" });
        if (!resp.ok) break;
        const next = Number(resp.headers.get("X-Transcript-Next"));
        const html = await resp.text();
        if (html.trim() !== "") {
          box.querySelector(":scope > p.empty")?.remove();
          const follow = from > 0 && !box.closest("section.tab").hidden && atEnd();
          box.insertAdjacentHTML("beforeend", html);
          attach();
          if (follow) goToEnd();
          offer();
        }
        if (!(next > from)) break;
        from = next;
      }
    } catch {
      // The Dashboard stopped: the page keeps what it read.
    }
  };
  if (box.dataset.events) {
    window.dashboardEvents.listen(box.dataset.events, ["transcript"], read)();
  } else {
    read();
  }
})();
