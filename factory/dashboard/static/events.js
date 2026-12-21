// Listens to the Server-Sent Events of the Dashboard, for the scripts of its
// pages, which load it before them. dashboardEvents.listen(url, names, read)
// opens the stream of url and calls read once on every connection, the first
// one and each one the browser makes again after it lost the Dashboard, and
// on every event named in names. It returns the function that asks for a
// read, so the page can ask for one too. read never fails. The data-live of
// the page says whether the stream is open.
// Without a build step: plain JavaScript that the browser runs as is.
window.dashboardEvents = {
  listen(url, names, read) {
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
          await read();
        } while (again);
      } finally {
        reading = false;
      }
    };
    const events = new EventSource(url);
    // The page says whether it is live, or waiting for the Dashboard.
    const live = (on) => (document.documentElement.dataset.live = on ? "on" : "off");
    events.addEventListener("open", () => live(true));
    events.addEventListener("error", () => live(false));
    events.addEventListener("open", reread);
    for (const name of names) events.addEventListener(name, reread);
    return reread;
  },
};
