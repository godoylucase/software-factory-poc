// The page of an Attempt: its tabs, and the transcript, which it reads from
// the data-src of "transcript" in pieces from an offset and adds at its end.
// It reads what is new when the Dashboard says the transcript changed, with
// a Server-Sent Event of the data-events of "transcript", and once on every
// connection, the first one and each one the browser makes again after it
// lost the Dashboard, so it completes itself while the Attempt runs. The
// answer says in X-Transcript-Next where the next read starts. The switch "show-thinking" shows the thinking of the model, hidden
// at first.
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
  // One read at a time: an event that comes while one goes on asks for one
  // more read after it, which may not have seen the change.
  let reading = false;
  let again = false;
  const read = async () => {
    if (reading) {
      again = true;
      return;
    }
    reading = true;
    try {
      again = false;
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
    } finally {
      reading = false;
    }
    if (again) read();
  };
  read();
  if (box.dataset.events) {
    const events = new EventSource(box.dataset.events);
    events.addEventListener("open", read);
    events.addEventListener("transcript", read);
  }
})();
