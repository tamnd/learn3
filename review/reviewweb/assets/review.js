// The script of the cards. Without it, each answer loads the page again.

const session = document.querySelector(".session");
const deck = document.querySelector(".deck");
const undo = document.querySelector(".undo");
const store = `answers-${session.dataset.person}`;

// The answers wait here until the server has them. So a person can go on without a network.
const waiting = () => {
  try {
    return JSON.parse(localStorage.getItem(store)) ?? [];
  } catch {
    return [];
  }
};
const keep = (list) => {
  try {
    if (list.length) localStorage.setItem(store, JSON.stringify(list));
    else localStorage.removeItem(store);
    return true;
  } catch {
    return false; // the browser stores nothing
  }
};

let sending = null;
// send gives all answers to the server, one packet after the other. The result says if none is left.
const send = () => (sending ??= (async () => {
  try {
    for (let list = waiting(); list.length; list = waiting()) {
      const some = list.slice(0, 100);
      const body = new URLSearchParams();
      for (const answer of some) for (const [name, value] of Object.entries(answer)) body.append(name, value);
      const got = await fetch("/review", { method: "POST", headers: { "X-Part": "1" }, body });
      // An answer that the server does not take will not be better the next time. A sign-in or a wait can help, so these keep the answers.
      if (!got.ok && ![400, 404, 413, 422].includes(got.status)) return false;
      if (got.redirected) return false;
      keep(waiting().slice(some.length));
    }
    return true;
  } catch {
    return false;
  } finally {
    sending = null;
    document.querySelector(".lost")?.toggleAttribute("hidden", !waiting().length);
  }
})());

const start = () => {
  const cards = [...deck.children];
  const meter = document.querySelector(".way progress");
  const count = document.querySelector(".count");
  const number = new Intl.NumberFormat(document.documentElement.lang);
  let shown = 0;

  const show = () => {
    shown = performance.now();
    const card = cards[0];
    for (const other of deck.children) other.hidden = other !== card;
    if (!card) return;
    card.querySelector("details").open = false;
    card.tabIndex = -1;
    card.focus({ preventScroll: true });
    if (card.getBoundingClientRect().top < 0) card.scrollIntoView();
  };

  const answer = async (card, grade) => {
    const { card: { value: id }, count: times } = card.elements;
    const list = [...waiting(), { card: id, grade, count: times.value, at: Date.now(), took: Math.round(performance.now() - shown) }];
    if (!keep(list)) return false;
    times.value = Number(times.value) + 1;
    cards.shift();
    // A card that the person did not know comes once more at the end.
    if (grade === "again" || (grade === "hard" && card.dataset.state !== "review")) {
      card.dataset.state = "learning";
      // The times on its buttons were for the first answer.
      for (const time of card.querySelectorAll(".grades span")) time.remove();
      cards.push(card);
    } else {
      meter.value += 1;
      const at = Math.min(meter.value + 1, meter.max);
      count.textContent = count.textContent.replace(/\d[\d.,]*/, number.format(at));
    }
    undo.hidden = false;
    if (cards.length) show();
    const sent = await send();
    if (cards.length) return true;
    const { more } = session.dataset;
    if (sent) location.assign(more ? `/review?more=${more}` : "/review");
    else deck.hidden = true;
    return true;
  };

  deck.addEventListener("submit", (e) => {
    const card = e.target;
    const grade = e.submitter?.value;
    if (!grade || card.dataset.plain) return;
    e.preventDefault();
    if (card !== cards[0]) return;
    answer(card, grade).then((ok) => {
      if (ok) return;
      card.dataset.plain = "1";
      card.requestSubmit(e.submitter);
    });
  });

  // A click on the card shows the answer too, but not the click that ends a selection.
  deck.addEventListener("click", (e) => {
    const sheet = e.target.closest(".sheet");
    if (sheet && !e.target.closest("a, summary") && getSelection().isCollapsed) sheet.querySelector("details").open = true;
  });

  // Space shows the answer, 1 to 4 are the buttons, and z takes the last answer back.
  document.addEventListener("keydown", (e) => {
    const card = cards[0];
    if (!card || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.target.closest("input, textarea, select, .menu")) return;
    const details = card.querySelector("details");
    if (e.key === "z" && !undo.hidden) {
      undo.requestSubmit();
    } else if (!details.open && e.key === " " && !e.target.closest("a, button, summary")) {
      e.preventDefault();
      details.open = true;
      card.querySelector('[value="good"]').focus({ preventScroll: true });
    } else if (details.open && /^[1-4]$/.test(e.key)) {
      e.preventDefault();
      card.querySelectorAll(".grades button")[e.key - 1].click();
    }
  });
  document.querySelector(".keys").hidden = false;
  show();
};

undo.addEventListener("submit", async (e) => {
  if (!waiting().length) return;
  // The last answer must be there before the server can take it back.
  e.preventDefault();
  if (await send()) undo.submit();
});
addEventListener("online", send);

// Answers from the last time go first, and then the page has the cards after them.
if (waiting().length) send().then((ok) => (ok ? location.reload() : start()));
else start();
