// The page of an Attempt: its tabs, and the transcript, which it reads from
// the data-src of "transcript" in pieces from an offset and adds at its end.
// It reads what is new when the Dashboard says the transcript changed: it
// listens to the Server-Sent Events of the data-events of "transcript" with
// events.js, which the page loads before it, so the transcript completes
// itself while the Attempt runs. The answer says in X-Transcript-Next where
// the next read starts. The switch "show-thinking" shows the thinking of the
// model, hidden at first.
// Without a build step: plain JavaScript that the browser runs as is.
(() => {
  const tabs = [...document.querySelectorAll("nav.tabs button[data-tab]")];
  for (const button of tabs) {
    button.addEventListener("click", () => {
      for (const b of tabs) b.setAttribute("aria-selected", String(b === button));
      for (const s of document.querySelectorAll("section.tab")) {
        s.hidden = s.dataset.tab !== button.dataset.tab;
      }
    });
  }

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
          box.insertAdjacentHTML("beforeend", html);
          attach();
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
