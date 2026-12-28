// The script of the notes. Each page works without it.

// "Today" is the day where the person is, which can be another one than on the server.
const now = new Date();
const today = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
for (const a of document.querySelectorAll("a[data-today]")) a.href = "/log/" + today;

// The versions of one hour differ in minutes, so they show the clock, also of the place where the person is.
for (const t of document.querySelectorAll("[data-clock] time")) t.textContent = new Date(t.dateTime).toLocaleString(document.documentElement.lang, { dateStyle: "medium", timeStyle: "medium" });

// The new link is on the page only once, so one button copies it.
for (const b of document.querySelectorAll("button[data-copy]")) {
  if (!navigator.clipboard) continue; // the person can still select the address
  b.hidden = false;
  b.onclick = async () => {
    await navigator.clipboard.writeText(b.dataset.copy);
    b.textContent = b.dataset.done;
  };
}

// change finds the one place where two texts differ: the start and the end of it in the first text, and the new words.
const change = (from, to) => {
  const most = Math.min(from.length, to.length);
  let start = 0, end = 0;
  while (start < most && from[start] === to[start]) start++;
  while (end < most - start && from[from.length - 1 - end] === to[to.length - 1 - end]) end++;
  return [start, from.length - end, to.slice(start, to.length - end)];
};

// both puts the changes of two texts into the text that they started from. It is null when they are in the same place.
const both = (base, mine, other) => {
  const [a, b, x] = change(base, mine);
  const [c, d, y] = change(base, other);
  if (b <= c) return base.slice(0, a) + x + base.slice(b, c) + y + base.slice(d);
  if (d <= a) return base.slice(0, c) + y + base.slice(d, a) + x + base.slice(b);
  return null;
};

// The editor saves by itself 2 seconds after the last change, and when the person goes to another page. Until the server has a text, the browser keeps it, so a lost network or a closed window loses nothing.
const write = (form) => {
  const { title, text, version, ref } = form.elements;
  const say = form.dataset;
  const state = form.querySelector(".state");
  let note = say.note;
  // What the server has. After a problem it does not have the text of the page.
  let on = note && !("unsaved" in say) ? { title: title.value, text: text.value } : {};
  let timer, saving, touched = false, stopped = false;

  const place = () => `note:${say.person}:${note || "new:" + (ref?.value ?? "") + title.defaultValue}`;
  const same = () => title.value === on.title && text.value === on.text;
  const nothing = () => !note && !text.value.trim() && title.value === title.defaultValue;
  const keep = () => {
    try {
      if (same()) localStorage.removeItem(place());
      else localStorage.setItem(place(), JSON.stringify({ version: version.value, title: title.value, text: text.value }));
    } catch {
      // A browser can have no place for it. The server still gets the text.
    }
  };
  const tell = (words, problem) => {
    state.textContent = words;
    state.classList.toggle("bad", Boolean(problem));
    if (problem) state.setAttribute("role", "alert");
    else state.removeAttribute("role");
  };
  const put = (next) => {
    const [a, b, words] = change(text.value, next);
    const move = (at) => (at <= a ? at : a + words.length + Math.max(0, at - b));
    const [start, end] = [move(text.selectionStart), move(text.selectionEnd)];
    text.value = next;
    text.setSelectionRange(start, end);
  };
  const stop = () => {
    stopped = true;
    tell(say.both, true);
  };

  const send = async () => {
    const sent = { title: title.value, text: text.value };
    const body = new URLSearchParams({ ...sent, version: version.value, ref: ref?.value ?? "" }).toString();
    tell(say.saving);
    let again = 2000;
    try {
      const answer = await fetch(note ? `/notes/${note}` : "/notes", {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded", "X-Part": "1" },
        body,
        keepalive: body.length < 60000, // the browser sends it also when the page closes, but not a larger one
      });
      if (answer.status === 409) return stop();
      if (answer.status === 422) {
        again = 0; // the same text would have the same problem
        return tell((await answer.json()).problem, true);
      }
      if (!answer.ok) throw new Error(answer.status);
      const got = await answer.json();
      if (!note) {
        localStorage.removeItem(place());
        note = got.id;
        form.action = `/notes/${note}`;
        history.replaceState(null, "", `/notes/${note}/edit`);
      }
      let server = sent.text;
      if (got.merged) {
        // Another device changed the note too. The person can have written more in the meantime.
        server = got.text ?? "";
        const next = both(sent.text, text.value, server);
        if (next === null) return stop();
        put(next);
      }
      version.value = got.version;
      on = { title: sent.title, text: server };
      tell(say.saved);
    } catch {
      tell(say.lost, true);
      again = 10000;
    } finally {
      keep();
      if (again && !stopped && !same()) later(again);
    }
  };
  // There is one save at a time. Without it, the second one would start from an old version.
  const save = async () => {
    clearTimeout(timer);
    while (saving) await saving;
    if (stopped || same() || nothing()) return;
    saving = send();
    await saving;
    saving = null;
  };
  const later = (time) => {
    clearTimeout(timer);
    timer = setTimeout(save, time);
  };

  form.addEventListener("input", () => {
    touched = true;
    keep();
    if (stopped) return;
    tell("");
    later(2000);
  });
  document.addEventListener("visibilitychange", () => { if (document.hidden && touched) save(); });
  addEventListener("online", () => { if (touched) save(); });
  form.addEventListener("keydown", (e) => {
    if (!e.ctrlKey && !e.metaKey) return;
    if (e.key === "Enter") form.requestSubmit();
    if (e.key === "s") {
      e.preventDefault();
      save();
    }
  });
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    await save();
    if (note && same()) return location.assign(`/notes/${note}`);
    if (!stopped && !nothing()) return; // the line above the text says why
    form.submit(); // the page of the server has both texts, or says what is missing
  });

  // The text that the browser kept, because the server did not get it.
  try {
    const kept = JSON.parse(localStorage.getItem(place()));
    if (kept && !("unsaved" in say) && (kept.title !== title.value || kept.text !== text.value)) {
      title.value = kept.title;
      text.value = kept.text;
      version.value = kept.version;
      touched = true;
      tell(say.found);
      later(2000);
    }
  } catch {
    // There is nothing to read.
  }
  look(form.querySelector(".preview"), text);
};

// around returns the paragraph or the block at the cursor.
const around = (text, at) => {
  let start = 0, here = 0, depth = 0, code = false, formula = false;
  for (const line of text.split("\n")) {
    const words = line.trim();
    if (words.startsWith("```")) code = !code;
    else if (!code && /^:::+\s*\S/.test(words)) depth++;
    else if (!code && /^:::+$/.test(words)) depth = Math.max(0, depth - 1);
    else if (!code && words.split("$$").length % 2 === 0) formula = !formula;
    if (!words && !depth && !code && !formula) {
      if (at <= here) break;
      start = here + line.length + 1;
    }
    here += line.length + 1;
    if (!words && at < start) return "";
  }
  return text.slice(start, here);
};

// look shows how the paragraph at the cursor will look, when it is more than plain words.
const more = /[$*`~\\]|\[\[|\]\(|:::|^\s*(?:[->]|\d+[.)])\s/m;
const look = (box, text) => {
  let timer, last = "", busy = false;
  const show = async () => {
    if (busy) return;
    const part = around(text.value, text.selectionStart);
    if (part === last) return;
    busy = true;
    last = part;
    let html = "";
    if (more.test(part)) {
      try {
        const answer = await fetch("/notes/preview", { method: "POST", body: new URLSearchParams({ text: part }) });
        if (answer.ok) html = await answer.text();
      } catch {
        // Without a network there is no preview, and the text is still in the field.
      }
    }
    box.innerHTML = html; // the server made it, as it makes the text of a page
    box.hidden = !html;
    busy = false;
    show();
  };
  const soon = () => {
    clearTimeout(timer);
    timer = setTimeout(show, 200);
  };
  text.addEventListener("input", soon);
  document.addEventListener("selectionchange", () => { if (document.activeElement === text) soon(); });
};

for (const form of document.querySelectorAll("form.writing")) write(form);
