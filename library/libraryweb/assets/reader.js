// The script of the reader. Each page works without it.

// Another language or theme opens at the same place: at the last theorem, figure or equation that starts above the middle of the window.
for (const look of document.querySelectorAll('form[action="/look"]')) {
  look.addEventListener("submit", () => {
    let place = "";
    for (const block of document.querySelectorAll(".text.book .block[id], .text.book .display[id]")) {
      if (block.getBoundingClientRect().top > innerHeight / 2) break;
      place = block.id;
    }
    if (scrollY > innerHeight / 4 && place) look.elements.back.value = location.pathname + "#" + place;
  });
}

// A hint, a solution or a statement in Lean opens below its block. The link leads to the page of the item, and this takes the part from there.
const open = new WeakMap(); // from a link to its part
document.addEventListener("click", async (e) => {
  const link = e.target.closest?.(".more a:not(.try)");
  if (!link || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  let part = open.get(link);
  if (part) {
    part.hidden = !part.hidden;
  } else {
    if (link.ariaBusy) return;
    link.ariaBusy = "true";
    try {
      const page = await fetch(link.href);
      if (!page.ok) throw new Error(page.status);
      part = new DOMParser().parseFromString(await page.text(), "text/html").getElementById(link.hash.slice(1));
      part.removeAttribute("id");
      part.className = "answer";
      part.role = "region";
      part.ariaLabel = link.textContent;
      link.closest(".block").append(part);
      open.set(link, part);
    } catch {
      location.assign(link.href);
      return;
    } finally {
      link.ariaBusy = null;
    }
  }
  link.ariaExpanded = String(!part.hidden);
});

// On the map, a concept under the pointer shows its own lines and the concepts at their ends.
for (const map of document.querySelectorAll(".map")) {
  const mark = (e) => {
    const box = e.type === "pointerover" || e.type === "focusin" ? e.target.closest("a") : null;
    const near = new Set([box?.dataset.box]);
    for (const line of map.querySelectorAll("path")) {
      const { from, to } = line.dataset;
      const on = box !== null && (from === box.dataset.box || to === box.dataset.box);
      line.classList.toggle("next", on);
      if (on) near.add(from).add(to);
    }
    for (const a of map.querySelectorAll("a")) a.classList.toggle("next", near.has(a.dataset.box));
  };
  for (const type of ["pointerover", "pointerleave", "focusin", "focusout"]) map.addEventListener(type, mark);
}
