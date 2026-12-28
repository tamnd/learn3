// The first page of a list asks for its part again when a conversation of the person changed.
const box = document.querySelector("[data-conversations]");
if (box) {
  let busy = false, again = false, started = false;
  const look = async () => {
    again = busy;
    if (busy) return;
    busy = true;
    try {
      const answer = await fetch(box.dataset.conversations);
      if (answer.ok && !answer.redirected) {
        const html = await answer.text(); // the server made it, as it makes the list of a page
        const here = box.contains(document.activeElement) && document.activeElement.getAttribute("href");
        box.innerHTML = html;
        if (here) box.querySelector(`a[href="${CSS.escape(here)}"]`)?.focus();
      }
    } catch {
      // Without a network the old list stays.
    }
    busy = false;
    if (again) look();
  };
  document.addEventListener("live", ({ detail: { kind } }) => {
    if (kind === "direct" || (kind === "ready" && started)) look();
    started = true;
  });
}
