// The script of the pages of the chat. Each page works without it: a form then loads its page again, and new messages come with a new load.

const { lang } = document.documentElement;
const clock = new Intl.DateTimeFormat(lang, { timeStyle: "short" });
const recent = new Intl.RelativeTimeFormat(lang, { numeric: "auto" });
const exact = new Intl.DateTimeFormat(lang, { dateStyle: "long", timeStyle: "short" });
const together = 5 * 60_000; // the server has the same number

// A message says at which hour it came, on the clock of the reader.
const dress = (row) => {
  const time = row.querySelector(".head time");
  if (!time) return;
  const at = new Date(time.dateTime);
  time.textContent = clock.format(at);
  time.title = exact.format(at);
};
// Some messages of one author that come soon one after the other have one head.
const join = (row) => {
  const { by, at, of } = row.dataset, before = row.previousElementSibling?.dataset;
  row.classList.toggle("joined", Boolean(by) && before?.by === by && before.of === of && at - before.at < together && new Date(+at).toDateString() === new Date(+before.at).toDateString() && !row.querySelector(".replied"));
  dress(row);
};
for (const row of document.querySelectorAll(".msg")) dress(row);

// The line above the first message of a day says "Today", "Yesterday", or the day.
const called = (at) => {
  const now = new Date(), past = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(at).setHours(0, 0, 0, 0)) / 864e5);
  const year = at.getFullYear() === now.getFullYear() ? undefined : "numeric";
  const name = past === 0 || past === 1 ? recent.format(-past, "day") : new Intl.DateTimeFormat(lang, { weekday: "long", day: "numeric", month: "long", year }).format(at);
  return name[0].toLocaleUpperCase(lang) + name.slice(1);
};
const days = () => {
  const old = new Map([...document.querySelectorAll(".messages > .day")].map((line) => [line.textContent, line]));
  let before;
  for (const row of document.querySelectorAll(".messages > .msg")) {
    const name = called(new Date(+row.dataset.at));
    if (name === before) continue;
    before = name;
    const line = old.get(name) ?? document.createElement("li"), { previousElementSibling: mark } = row;
    if (!old.delete(name)) {
      line.className = "day";
      line.textContent = name;
    }
    const next = mark?.matches(".seen") ? mark : row;
    if (next.previousElementSibling !== line) next.before(line);
  }
  for (const line of old.values()) line.remove();
};
days();

// The menu of a message near the end of the window opens above its button.
document.querySelector(".messages")?.addEventListener("toggle", ({ target }) => {
  if (!target.open || !target.matches(".menu")) return;
  target.classList.remove("rise");
  const { bottom, height } = target.querySelector("ul").getBoundingClientRect();
  target.classList.toggle("rise", bottom > innerHeight && target.getBoundingClientRect().top > height);
}, true);

// Enter sends the message on a device with a keyboard. In an open formula or an open block of code it makes a new line.
const form = document.querySelector("form.chat");
const field = form?.elements.text;
const named = form?.querySelector(".headed");
// The button for a topic opens the field for its name. When it closes, the message has no topic.
named?.addEventListener("toggle", () => {
  const { name } = form.elements;
  if (!named.open) name.value = "";
  else if (!name.value) name.focus();
});
const inside = (text) => [/^\s*```/gm, /^\s*:::/gm, /\$\$/g].some((mark) => (text.match(mark)?.length ?? 0) % 2);
if (form && matchMedia("(hover: hover) and (pointer: fine)").matches) {
  form.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || e.shiftKey || e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.keyCode === 229) return;
    if (e.target === form.elements.name) {
      e.preventDefault();
      field.focus();
    } else if (e.target === field && !inside(field.value.slice(0, field.selectionStart))) {
      e.preventDefault();
      if (field.value.trim()) form.requestSubmit(form.querySelector("button.main"));
    }
  });
}

// Work that runs once at a time. A call during the work makes it run once more. Without a network the page stays as it is, and the stream says when it is back.
const serial = (work) => {
  let busy = false, again = false;
  const run = async () => {
    again = busy;
    if (busy) return;
    busy = true;
    await work().catch(() => {});
    busy = false;
    if (again) run();
  };
  return run;
};
// The server made the HTML, as it makes the messages of a page.
const rows = (html) => {
  const made = document.createElement("template");
  made.innerHTML = html;
  return made.content.querySelectorAll(".msg");
};

// The list of the topics of a channel. The page asks for it again after each new message.
const topics = document.querySelector("#topics[data-from]");
if (topics) {
  const look = serial(async () => {
    const answer = await fetch(topics.dataset.from);
    if (!answer.ok || answer.redirected) return;
    const html = await answer.text(); // the server made it, as it makes the list of a page
    const here = topics.contains(document.activeElement) && document.activeElement.getAttribute("href");
    topics.innerHTML = html;
    if (here) topics.querySelector(`a[href="${CSS.escape(here)}"]`)?.focus();
  });
  document.addEventListener("live", ({ detail: { kind, data } }) => {
    if (kind === "ready" || kind === "chat.read" || ((kind === "chat" || kind === "chat.change") && data.channel === topics.dataset.channel)) look();
  });
}

// A conversation without a message changes with the first one. A sender who waits can write again when somebody accepts.
const empty = document.querySelector("[data-empty]")?.dataset.empty;
const waits = document.querySelector("[data-waits]")?.dataset.waits;
if (empty || waits) {
  document.addEventListener("live", ({ detail: { kind, data } }) => {
    if (kind === "chat" && data.channel === empty && !field?.value) location.reload();
    if (kind === "direct" && data.space === waits) location.reload();
  });
}

// The messages of a topic.
const list = document.querySelector(".messages[data-topic]");

// The page says again and again that its reader is here, and that the reader writes. The answer has the other people. The server forgets a page that is silent for 90 seconds.
let wrote = () => {}; // a message of a person came
const here = document.querySelector("#here");
if (here) {
  const { chat, me } = here.dataset, line = document.querySelector(".writes");
  let timer, last = 0, typed = 0, off = false;
  const beat = async (topic = "") => {
    if (off || document.hidden) return;
    clearTimeout(timer);
    timer = setTimeout(beat, 40_000);
    last = Date.now();
    try {
      const answer = await fetch(`/chat/${chat}/here`, { method: "POST", body: new URLSearchParams({ topic }) });
      off = answer.status === 204 || answer.redirected; // the group is too large, or the person signed out
      if (answer.status === 200 && !off) here.innerHTML = await answer.text(); // the server made it
    } catch {
      // Without a network the old names stay.
    }
  };
  beat();

  const writers = new Map(), unseen = new Map(); // people, with the timer or with the time of the last look
  const names = () => JSON.parse(here.firstElementChild?.dataset.names ?? "{}");
  const say = () => {
    const all = names(), who = [...writers.keys()].map((x) => all[x]).filter(Boolean);
    const { single, pair, several } = line.dataset;
    line.hidden = !who.length;
    line.textContent = ["", single, pair][who.length]?.replace(/\{(\d)\}/g, (_, n) => who[n]) ?? several;
  };
  wrote = (person) => {
    if (person === me) typed = 0; // the next message is a new signal
    clearTimeout(writers.get(person));
    if (writers.delete(person)) say();
  };
  document.addEventListener("live", async ({ detail: { kind, data } }) => {
    if (kind === "ready" && Date.now() - last > 5_000) beat();
    if (kind !== "chat.writes" || !line || data.topic !== list?.dataset.topic || data.person === me) return;
    const { person } = data;
    if (!names()[person]) {
      // Somebody who came a moment ago, or a person whom the reader does not want to see. The answer has no name for that one.
      if (Date.now() - (unseen.get(person) ?? 0) < 40_000) return;
      unseen.set(person, Date.now());
      await beat();
      if (!names()[person]) return;
    }
    clearTimeout(writers.get(person));
    writers.set(person, setTimeout(wrote, 7_000, person));
    say();
  });
  if (list) {
    field?.addEventListener("input", () => {
      if (!field.value.trim()) typed = 0;
      else if (Date.now() - typed > 4_000) {
        typed = Date.now();
        beat(list.dataset.topic);
      }
    });
  }
}

const bottom = document.querySelector(".bottom");
const stuck = document.querySelector(".stuck");

// The last line of the window above the form. The messages end there when the reader is at the end.
const line = () => innerHeight - (stuck ? stuck.offsetHeight + parseFloat(getComputedStyle(stuck).bottom) : 0);
const atEnd = () => bottom.getBoundingClientRect().bottom <= line() + 60;
const toEnd = () => scrollBy({ top: bottom.getBoundingClientRect().bottom - line(), behavior: "instant" });

// A new visit starts at the first new message, or at the end. When the browser goes back to the page it knows the place itself.
if (bottom?.id && location.hash === "#new" && performance.getEntriesByType("navigation")[0]?.type === "navigate") {
  toEnd();
  addEventListener("load", toEnd, { once: true });
}

if (list) {
  let { topic } = list.dataset;
  const jump = document.querySelector(".jump");
  let ended = "end" in list.dataset; // the page shows the newest message

  // Two messages that come at the same moment can arrive in the other order, so each one finds its place by its id.
  const add = (html) => {
    let news = false;
    for (const row of rows(html)) {
      if (document.getElementById(row.id)) continue;
      let before = list.lastElementChild;
      while (before && !(before.id < row.id && before.matches(".msg"))) before = before.previousElementSibling;
      if (before) before.after(row);
      else list.append(row);
      join(row);
      wrote(row.dataset.by);
      if (row.nextElementSibling?.matches(".msg")) join(row.nextElementSibling);
      news = true;
    }
    if (news) {
      days();
      document.querySelector("main > .empty")?.remove();
    }
    return news;
  };

  const ask = (what) => {
    if (form) what.answer = "1";
    return fetch(`/topics/${topic}/since?${new URLSearchParams(what)}`);
  };
  const look = serial(async () => {
    for (let round = 0, more = ended; more; round++) {
      if (round === 5) {
        // The reader was away for a long time. The link then loads the page again.
        ended = jump.hidden = false;
        return;
      }
      const stay = atEnd(), after = list.querySelector(".msg:last-child")?.id.slice(1) ?? "";
      const answer = await ask(stay ? { after, seen: "1" } : { after });
      if (!answer.ok || answer.redirected) return;
      const news = add(await answer.text());
      if (news && stay) toEnd();
      else if (news) jump.hidden = false;
      more = answer.headers.has("X-More");
    }
  });

  // A message that changed comes again, or goes away when it is not there any more. The ones that answer it show its beginning, so they come again too.
  const renew = async (id) => {
    for (const old of document.querySelectorAll(`#m${id}, .msg[data-reply="${id}"]`)) {
      const answer = await ask({ only: old.id.slice(1) });
      if (!answer.ok || answer.redirected || !old.isConnected) continue;
      const [row] = rows(await answer.text()), after = old.nextElementSibling;
      if (row) {
        old.replaceWith(row);
        join(row);
      } else {
        old.remove();
      }
      if (after?.matches(".msg")) join(after);
      days();
    }
  };

  // The topic has another name or other messages, or the page can have missed a change. So all of it comes again, and the text in the form stays.
  const parts = (page) => {
    const all = [...page.querySelector("main").children], log = all.findIndex((x) => x.matches("[role=log]"));
    return [all.slice(0, log), all.slice(log + 1, all.findIndex((x) => x.matches(".bottom")))];
  };
  const reload = async () => {
    const query = new URLSearchParams(location.search);
    query.delete("done");
    const answer = await fetch(`/topics/${topic}?${query}`, { headers: { "X-Part": "1" } });
    const page = new DOMParser().parseFromString(await answer.text(), "text/html");
    const fresh = page.querySelector(".messages[data-topic]");
    if (!fresh) {
      if (answer.status < 500 && !field?.value) location.reload(); // the page then says what happened
      return;
    }
    const stay = atEnd(), first = [...list.children].find((x) => x.getBoundingClientRect().bottom > 0 && x.id);
    const top = first?.getBoundingClientRect().top;
    const [above, below] = parts(document), [up, down] = parts(page), log = list.parentElement;
    for (const x of up) x.querySelector("#here")?.replaceWith(here);
    for (const x of [...above, ...below]) x.remove();
    log.before(...up);
    log.after(...down);
    list.replaceChildren(...fresh.childNodes);
    for (const row of list.querySelectorAll(".msg")) dress(row);
    days();
    bottom.id = page.querySelector(".bottom").id;
    document.title = page.title;
    ended = "end" in fresh.dataset;
    if (fresh.dataset.topic !== topic) {
      topic = list.dataset.topic = fresh.dataset.topic;
      history.replaceState(null, "", `/topics/${topic}`);
      if (form) form.action = `/topics/${topic}`;
    }
    const same = first && document.getElementById(first.id);
    if (stay && ended) toEnd();
    else if (same) scrollBy({ top: same.getBoundingClientRect().top - top, behavior: "instant" });
    look();
  };

  // One change after the other, so that an old answer does not replace a new one.
  let changes = Promise.resolve();
  const later = (change) => { changes = changes.then(change).catch(() => {}); };
  let ready = false;
  document.addEventListener("live", ({ detail: { kind, data } }) => {
    if (kind === "ready") {
      if (ready) later(reload);
      else look();
      ready = true;
    } else if (data?.topic !== topic) {
      return;
    } else if (kind === "chat" && !document.getElementById("m" + data.message)) {
      look();
    } else if (kind === "chat.change") {
      later(data.message ? () => renew(data.message) : reload);
    }
  });
  addEventListener("scroll", () => {
    if (jump.hidden || !ended || !atEnd()) return;
    jump.hidden = true;
    look(); // the server then knows that the reader saw them
  }, { passive: true });
  jump.addEventListener("click", (e) => {
    e.preventDefault();
    if (ended) toEnd();
    else location.assign(`/topics/${topic}?now=${Date.now()}#new`); // a new address, so that the browser loads the page
  });

  if (form) {
    const answering = form.querySelector(".answering");
    const { reply, nonce } = form.elements;
    // A formula has its source next to it, for programs that read the page aloud or copy it.
    const words = (text) => {
      const copy = text.cloneNode(true);
      for (const source of copy.querySelectorAll("annotation")) source.remove();
      return copy.textContent.trim().replace(/\s+/g, " ").slice(0, 200);
    };
    const answer = (row) => {
      const stay = atEnd();
      reply.value = row ? row.id.slice(1) : "";
      answering.querySelector("b").textContent = row?.querySelector(".by b")?.textContent ?? "";
      answering.querySelector("p .quiet").textContent = row ? words(row.querySelector(".veil:not([open]) span, .text")) : "";
      answering.hidden = !row;
      if (stay) toEnd(); // the form is higher now
    };
    list.addEventListener("click", (e) => {
      const link = e.target.closest("[data-answer]");
      if (!link || e.ctrlKey || e.metaKey || e.shiftKey) return;
      e.preventDefault();
      link.closest("details")?.removeAttribute("open");
      answer(link.closest(".msg"));
      field.focus();
    });
    answering.querySelector("a").addEventListener("click", (e) => {
      e.preventDefault();
      answer();
      field.focus();
    });

    let sending = false;
    const problem = document.createElement("p");
    problem.className = "problem";
    problem.setAttribute("role", "alert");
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (sending || !field.value.trim()) return;
      if (!ended) return form.submit(); // the page shows older messages, so the browser goes to the new one
      sending = field.readOnly = true;
      problem.remove();
      let sent;
      try {
        sent = await fetch(form.action, { method: "POST", headers: { "X-Part": "1" }, body: new URLSearchParams(new FormData(form)) });
        if (!sent.ok || sent.redirected) return form.submit(); // the page then says what is wrong
        add(await sent.text());
        form.querySelector("#problem")?.remove();
        field.value = "";
        field.dispatchEvent(new Event("input", { bubbles: true }));
        nonce.value = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
        answer();
        toEnd();
        look();
      } catch {
        // The same nonce goes with the next try, so a message that did arrive is not there two times.
        problem.textContent = form.dataset.failed;
        form.querySelector(".paper").prepend(problem);
      } finally {
        sending = field.readOnly = false;
        field.focus();
      }
    });
  }
}
