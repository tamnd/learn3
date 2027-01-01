// The clock of a study room, on its own page and in the bar of each other page. The start and the two lengths come from the server, so all people have the same time.
const clock = document.querySelector("[data-room]");

// The page of a room changes without loading again. Each part with data-swap has a text there that changes when the part does. A part in which the person writes stays as it is.
let busy = false, again = false;
async function fresh() {
  if (!document.querySelector("[data-swap]")) return;
  if (busy) { again = true; return; }
  busy = true;
  try {
    const answer = await fetch(location.pathname);
    if (!answer.ok) return;
    const page = new DOMParser().parseFromString(await answer.text(), "text/html");
    for (const old of document.querySelectorAll("[data-swap]")) {
      const now = page.getElementById(old.id);
      if (now && now.dataset.swap !== old.dataset.swap && ![...old.querySelectorAll("textarea")].some((t) => t.value)) old.replaceWith(now);
    }
  } catch { /* the next signal tries again */ } finally {
    busy = false;
    if (again) { again = false; fresh(); }
  }
}

if (clock) {
  const { room, began, work, rest, now, pause, again: on } = clock.dataset;
  const face = clock.querySelector("[data-left]"), circle = clock.querySelector("circle + circle"), status = clock.querySelector("[role=status]");
  const ahead = now - Date.now(), long = work * 60_000, both = long + rest * 60_000;
  const look = () => {
    const at = Math.max(0, Date.now() + ahead - began) % both;
    return at < long ? { left: long - at, all: long } : { left: both - at, all: both - long, rests: true };
  };
  let rests = look().rests;
  const tick = () => {
    const { left, all, rests: then } = look(), s = Math.ceil(left / 1000);
    face.textContent = face.dataset.left === "minutes" ? Math.ceil(s / 60) : `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
    circle.setAttribute("stroke-dasharray", `${100 * left / all} 100`);
    if (then === rests) return;
    rests = then;
    clock.classList.toggle("pause", Boolean(rests));
    status.textContent = rests ? pause : on;
    fresh();
  };
  tick();
  setInterval(tick, 1000);

  // The server forgets a person who does not call for 90 seconds. A browser calls less often for a page that nobody sees, and this is enough then too.
  setInterval(async () => {
    const answer = await fetch(`/study/${room}/here`, { method: "POST" }).catch(() => null);
    if (!answer || answer.ok || answer.status === 429 || answer.status >= 500) return;
    if (clock.matches("a")) clock.remove();
    else location.reload(); // the room is over
  }, 40_000);
}

document.addEventListener("live", ({ detail: { kind } }) => {
  if (kind === "room" || kind === "ready" || (kind === "chat" && clock?.matches(".pause"))) fresh();
});
