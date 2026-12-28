// The script of the pages of the chat. Each page works without it: a form then loads its page again, and new messages come with a new load.

const { lang } = document.documentElement;
const clock = new Intl.DateTimeFormat(lang, { timeStyle: "short" });
const dated = new Intl.DateTimeFormat(lang, { dateStyle: "medium", timeStyle: "short" });
const exact = new Intl.DateTimeFormat(lang, { dateStyle: "long", timeStyle: "short" });
const together = 5 * 60_000; // the server has the same number

// A message says at which hour it came, on the clock of the reader. A message without its own head stands under one with the day.
const dress = (row) => {
  const time = row.querySelector(".head time");
  if (!time) return;
  const at = new Date(time.dateTime);
  const near = row.classList.contains("joined") || at.toDateString() === new Date().toDateString();
  time.textContent = (near ? clock : dated).format(at);
  time.title = exact.format(at);
};
// Some messages of one author that come soon one after the other have one head.
const join = (row) => {
  const { by, at } = row.dataset, before = row.previousElementSibling?.dataset;
  row.classList.toggle("joined", Boolean(by) && before?.by === by && at - before.at < together && !row.querySelector(".replied"));
  dress(row);
};
for (const row of document.querySelectorAll(".msg")) dress(row);

// Enter sends the message on a device with a keyboard. In an open formula or an open block of code it makes a new line.
const form = document.querySelector("form.chat");
const field = form?.elements.text;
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

// The list of the topics of a channel. The page asks for it again after each new message.
const topics = document.querySelector("#topics[data-from]");
if (topics) {
  let busy = false, again = false;
  const look = async () => {
    again = busy;
    if (busy) return;
    busy = true;
    try {
      const answer = await fetch(topics.dataset.from);
      if (answer.ok && !answer.redirected) {
        const html = await answer.text(); // the server made it, as it makes the list of a page
        const here = topics.contains(document.activeElement) && document.activeElement.getAttribute("href");
        topics.innerHTML = html;
        if (here) topics.querySelector(`a[href="${CSS.escape(here)}"]`)?.focus();
      }
    } catch {
      // Without a network the old list stays.
    }
    busy = false;
    if (again) look();
  };
  document.addEventListener("live", ({ detail: { kind, data } }) => {
    if (kind === "ready" || kind === "chat.read" || (kind === "chat" && data.channel === topics.dataset.channel)) look();
  });
}

// The messages of a topic.
const list = document.querySelector(".messages[data-topic]");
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
  const { topic } = list.dataset;
  const jump = document.querySelector(".jump");
  let ended = "end" in list.dataset; // the page shows the newest message

  // Two messages that come at the same moment can arrive in the other order, so each one finds its place by its id.
  const add = (html) => {
    const made = document.createElement("template");
    made.innerHTML = html; // the server made it, as it makes the messages of a page
    let news = false;
    for (const row of [...made.content.querySelectorAll(".msg")]) {
      if (document.getElementById(row.id)) continue;
      let before = list.lastElementChild;
      while (before && !(before.id < row.id && before.matches(".msg"))) before = before.previousElementSibling;
      if (before) before.after(row);
      else list.append(row);
      join(row);
      if (row.nextElementSibling?.matches(".msg")) join(row.nextElementSibling);
      news = true;
    }
    if (news) document.querySelector("main > .empty")?.remove();
    return news;
  };

  let busy = false, again = false;
  const look = async () => {
    again = busy;
    if (busy || !ended) return;
    busy = true;
    try {
      for (let round = 0, more = true; more; round++) {
        if (round === 5) {
          // The reader was away for a long time. The link then loads the page again.
          ended = false;
          jump.hidden = false;
          break;
        }
        const stay = atEnd();
        const ask = new URLSearchParams({ after: list.querySelector(".msg:last-child")?.id.slice(1) ?? "" });
        if (form) ask.set("answer", "1");
        if (stay) ask.set("seen", "1");
        const answer = await fetch(`/topics/${topic}/since?${ask}`);
        if (!answer.ok || answer.redirected) break;
        const news = add(await answer.text());
        if (news && stay) toEnd();
        else if (news) jump.hidden = false;
        more = answer.headers.has("X-More");
      }
    } catch {
      // Without a network the page stays as it is. The stream says when it is back.
    }
    busy = false;
    if (again) look();
  };
  document.addEventListener("live", ({ detail: { kind, data } }) => {
    if (kind === "ready" || (kind === "chat" && data.topic === topic && !document.getElementById("m" + data.message))) look();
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
      reply.value = row ? row.id.slice(1) : "";
      answering.querySelector("b").textContent = row?.querySelector(".by b")?.textContent ?? "";
      answering.querySelector("p .quiet").textContent = row ? words(row.querySelector(".text")) : "";
      answering.hidden = !row;
    };
    list.addEventListener("click", (e) => {
      const link = e.target.closest(".reply");
      if (!link || e.ctrlKey || e.metaKey || e.shiftKey) return;
      e.preventDefault();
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
