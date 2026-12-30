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

// The bar of a section: how much is read, how many minutes are left, and the button to share.
const way = document.querySelector(".way");
const text = document.querySelector("article .text.book");
if (way) {
  const line = way.querySelector(".way-line"), left = way.querySelector(".left"), all = Number(left?.dataset.minutes);
  let last = scrollY, wait = false;
  const move = () => {
    wait = false;
    const end = text.getBoundingClientRect().bottom + scrollY - innerHeight; // the place where the last line is on the screen
    const part = end > 0 ? Math.min(1, Math.max(0, scrollY / end)) : 1;
    line.style.transform = `scaleX(${part})`;
    if (left) {
      const minutes = Math.ceil(all * (1 - part));
      if (minutes) left.textContent = left.dataset[minutes === 1 ? "one" : "more"].replace("0", minutes);
      left.hidden = !minutes;
    }
    if (Math.abs(scrollY - last) < 8) return; // a finger is never still
    way.classList.toggle("away", scrollY > last && scrollY > 120);
    last = scrollY;
  };
  addEventListener("scroll", () => {
    if (!wait) requestAnimationFrame(move);
    wait = true;
  }, { passive: true });
  move();

  const share = way.querySelector(".share");
  share.hidden = !(navigator.share || navigator.clipboard);
  share.onclick = async () => {
    const url = location.origin + location.pathname;
    try {
      if (navigator.share) return await navigator.share({ title: document.title, url });
      await navigator.clipboard.writeText(url);
      const words = share.lastElementChild, old = words.textContent;
      words.textContent = share.dataset.copied;
      share.classList.add("done");
      setTimeout(() => {
        words.textContent = old;
        share.classList.remove("done");
      }, 2000);
    } catch {} // the person closed the window of the system
  };
}

// The forms at the end of a section change only the end and the list of the chapter, so the page stays where it is.
const change = async (form, name, value) => {
  const body = new URLSearchParams(new FormData(form));
  if (name) body.set(name, value);
  const old = document.getElementById("read");
  const draft = form.querySelector("#sentence") ? "" : old.querySelector("#sentence")?.value;
  const answer = await fetch(form.action, { method: "POST", body });
  if (!answer.ok) throw new Error(answer.status);
  const page = new DOMParser().parseFromString(await answer.text(), "text/html");
  const end = page.getElementById("read");
  if (!end) throw new Error("no end");
  end.classList.toggle("now", form.matches(".ended"));
  if (draft && end.querySelector("#sentence")) end.querySelector("#sentence").value = draft;
  if (old.querySelector("#cards[open]")) end.querySelector("#cards")?.toggleAttribute("open", true);
  old.replaceWith(end);
  document.querySelector(".side .contents")?.replaceWith(page.querySelector(".side .contents"));
};
document.addEventListener("submit", async (e) => {
  const form = e.target;
  if (!form.closest("#read") || e.defaultPrevented) return;
  e.preventDefault();
  if (form.ariaBusy) return;
  form.ariaBusy = "true";
  const { name, value } = e.submitter ?? {};
  auto = false; // the person decides now
  try {
    await change(form, name, value);
    const end = document.getElementById("read");
    end.tabIndex = -1;
    end.focus({ preventScroll: true });
  } catch {
    if (name) form.append(Object.assign(document.createElement("input"), { type: "hidden", name, value }));
    form.submit(); // the page of the server says what is wrong
  }
});

// A section is read when its end was on the screen, and the page was open for a quarter of its minutes.
let auto = true;
const mark = document.querySelector("#read form[data-minutes]");
if (mark) {
  let seconds = 0, seen = false;
  const look = new IntersectionObserver((list) => { seen ||= list.some((x) => x.isIntersecting); });
  look.observe(mark);
  const clock = setInterval(() => {
    if (!document.hidden) seconds++;
    if (auto && !(seen && seconds >= mark.dataset.minutes * 15)) return;
    clearInterval(clock);
    look.disconnect();
    if (auto) change(mark).catch(() => {}); // the button is still there
  }, 1000);
}
