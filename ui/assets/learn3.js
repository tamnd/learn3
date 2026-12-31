// The script of the shell. Each page works without it.

// A time says how long ago it was. The title gives the full time where the reader is.
const full = new Intl.DateTimeFormat(document.documentElement.lang, { dateStyle: "long", timeStyle: "short" });
for (const t of document.querySelectorAll("time[datetime]")) t.title = full.format(new Date(t.dateTime));

// Where the hour matters, as for the versions of a text, a time shows the clock of the reader.
for (const t of document.querySelectorAll("[data-clock] time")) t.textContent = new Date(t.dateTime).toLocaleString(document.documentElement.lang, { dateStyle: "medium", timeStyle: t.closest("[data-clock]").dataset.clock || "medium" });

// From one hour to another, as for a meeting, a text shows the clock of the reader. When this is not the clock of the place, the title keeps the first text.
for (const t of document.querySelectorAll("[data-from]")) {
  const lang = document.documentElement.lang.replace(/^en$/, "en-GB"); // the server writes the day before the month too
  const say = (more) => {
    const [from, to] = [new Date(t.dataset.from), new Date(t.dataset.to)];
    const [day, hour] = [{ weekday: "long", day: "numeric", month: "long", year: "numeric" }, { hour: "2-digit", minute: "2-digit", hourCycle: "h23", ...more }];
    const days = new Intl.DateTimeFormat(lang, { ...day, timeZone: more?.timeZone });
    // Some languages write the hour first. The day is more important here, so it stands first in all of them.
    if (days.format(from) === days.format(to)) return `${days.format(from)}, ${new Intl.DateTimeFormat(lang, hour).formatRange(from, to)}`;
    return new Intl.DateTimeFormat(lang, { ...day, ...hour }).formatRange(from, to);
  };
  try {
    if (say() === say({ timeZone: t.dataset.zone })) t.lastElementChild.hidden = true;
    else [t.title, t.textContent] = [t.textContent, say({ timeZoneName: "short" })];
  } catch {} // an old browser does not know the time zone, and the text of the server stays
}

// A secret address is on the page only once, so one button copies it.
for (const b of document.querySelectorAll("button[data-copy]")) {
  if (!navigator.clipboard) continue; // the person can still select the address
  b.hidden = false;
  b.onclick = async () => {
    await navigator.clipboard.writeText(b.dataset.copy);
    b.textContent = b.dataset.done;
  };
}

// A day of a person begins on their own clock, so the site needs their time zone once. They can change it in the settings.
const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
if (timeZone && "asksZone" in document.body.dataset) fetch("/look", { method: "POST", body: new URLSearchParams({ zone: timeZone }), redirect: "manual" }).catch(() => {});
document.getElementById("zones")?.append(...(Intl.supportedValuesOf?.("timeZone") ?? []).map((value) => Object.assign(document.createElement("option"), { value })));

// The language and the colours change at once, so the button is not necessary.
const look = document.querySelector("form.look");
if (look) {
  look.querySelector("button").hidden = true;
  look.addEventListener("change", () => look.requestSubmit());
}

// A menu closes with Escape and with a click outside.
const menus = () => document.querySelectorAll("details.menu[open]");
document.addEventListener("click", (e) => {
  for (const m of menus()) if (!m.contains(e.target)) m.open = false;
});
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  for (const m of menus()) {
    m.open = false;
    m.querySelector("summary").focus();
  }
});

// The server guesses which texts are too long for a list. When all of a text is there, the link to the rest is not necessary.
for (const cut of document.querySelectorAll(".cut + .whole")) {
  const text = cut.previousElementSibling;
  cut.hidden = text.scrollHeight <= text.clientHeight + 1;
}

// The editor shows how many characters there are when the text is nearly too long, and how the text will look when it is more than plain words. Ctrl+Enter sends it.
const more = /[$*`~\\]|\[\[|\]\(|:::|^\s*(?:[->]|\d+[.)])\s/m;
const number = new Intl.NumberFormat(document.documentElement.lang);
for (const box of document.querySelectorAll(".editor")) {
  const field = box.querySelector("textarea");
  const preview = box.querySelector(".preview");
  const count = field.form.querySelector(".count");
  const max = Number(box.dataset.max);
  let timer, last = "", busy = false, sent = false;

  const show = async () => {
    if (busy || field.value === last) return;
    busy = true;
    last = field.value;
    let html = "";
    if (more.test(last)) {
      try {
        const answer = await fetch("/api/v1/preview", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text: last, profile: box.dataset.profile }) });
        if (answer.ok) html = (await answer.json()).html;
      } catch {
        // Without a network there is no preview, and the text is still in the field.
      }
    }
    preview.firstElementChild.innerHTML = html; // the server made it, as it makes the text of a page
    preview.hidden = !html;
    busy = false;
    show();
  };
  const changed = () => {
    clearTimeout(timer);
    timer = setTimeout(show, 200);
    if (!count) return;
    const n = [...field.value.trim()].length;
    count.hidden = n < max * 0.8;
    count.textContent = `${number.format(n)} / ${number.format(max)}`;
    count.classList.toggle("over", n > max);
  };
  field.addEventListener("input", changed);
  field.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) field.form.requestSubmit(field.form.querySelector("button.main"));
  });
  field.form.addEventListener("submit", (e) => {
    // A second click does not send the text again, and a picture that is on its way comes first.
    if (sent || field.form.querySelector("[aria-busy]")) return e.preventDefault();
    sent = true;
    setTimeout(() => { sent = !e.defaultPrevented; }); // a script that sends the form itself keeps the page, so the next text can go too
  });
  addEventListener("pageshow", () => { sent = false; });
  changed();
  if (location.hash === "#" + field.id) field.focus();
}

// A wide formula, table or code scrolls to the side. A person without a mouse can scroll it only when the key Tab stops there.
const wide = () => {
  for (const box of document.querySelectorAll(".text :is(pre, .display, .table)")) {
    if (box.scrollWidth > box.clientWidth) box.tabIndex = 0;
    else box.removeAttribute("tabindex");
  }
};
wide();
addEventListener("resize", wide);
document.addEventListener("keydown", (e) => { if (e.key === "Tab") wide(); }, true);

// While a person writes "[[ran" or "#rank" in a text, the page offers the concepts of the books with this name. A click puts the link to the concept in the place of the words.
for (const box of document.querySelectorAll(".offers")) {
  const field = box.previousElementSibling;
  const list = box.querySelector("ul");
  let timer, asked = "";

  // The words before the caret that can be a concept: a part of a name after "[[", or a whole name after "#".
  const words = () => {
    if (field.selectionStart !== field.selectionEnd) return null;
    const before = field.value.slice(0, field.selectionStart);
    const link = /\[\[([^\[\]|\n]{2,60})$/.exec(before);
    if (link) return { at: link.index, words: link[1].trim(), exact: false };
    const tag = /(?:^|[\s(])#(\p{L}[\p{L}\p{M}\p{N}-]{1,60}) ?$/u.exec(before);
    return tag && { at: before.lastIndexOf("#"), words: tag[1], exact: true };
  };
  const clear = () => {
    asked = "";
    list.replaceChildren();
  };
  // A long text fills the page, so there the offer is directly below the line with the words, or above it near the end of the window. A copy of the text before the words tells where that line is.
  const place = (at) => {
    if (!field.closest(".writing")) return;
    const look = getComputedStyle(field), copy = document.createElement("div");
    Object.assign(copy.style, { position: "absolute", visibility: "hidden", width: field.clientWidth + "px", font: look.font, letterSpacing: look.letterSpacing, whiteSpace: "pre-wrap", overflowWrap: "break-word" });
    copy.textContent = field.value.slice(0, at) + "[[";
    field.after(copy);
    const end = copy.offsetHeight - field.scrollTop;
    copy.remove();
    const room = visualViewport.height - 72 - field.getBoundingClientRect().top;
    const up = end + box.offsetHeight > room ? box.offsetHeight + parseFloat(look.lineHeight) + 8 : 0;
    box.style.top = field.offsetTop + end + 4 - up + "px";
  };
  const put = (write) => {
    const here = words();
    if (!here) return clear();
    const end = field.selectionStart;
    const closed = !here.exact && field.value.startsWith("]]", end) ? 2 : 0;
    const space = here.exact && field.value[end - 1] === " " ? " " : "";
    field.focus();
    field.setRangeText(write + space, here.at, end + closed, "end");
    field.dispatchEvent(new Event("input", { bubbles: true }));
    clear();
  };
  const offer = async () => {
    const here = words();
    if (!here) return clear();
    const query = new URLSearchParams({ words: here.words, exact: here.exact }).toString();
    if (query === asked) return place(here.at);
    asked = query;
    let found = [];
    try {
      const answer = await fetch(box.dataset.from + "?" + query);
      if (answer.ok) found = (await answer.json()).items;
    } catch {
      // Without a network there is no offer.
    }
    if (query !== asked) return; // the person wrote more
    list.replaceChildren(...found.map((c) => {
      const row = document.createElement("li"), button = document.createElement("button"), book = document.createElement("span");
      button.type = "button";
      book.className = "quiet";
      book.textContent = c.place;
      button.append(c.title, " ", book);
      button.addEventListener("click", () => put(c.write));
      row.append(button);
      return row;
    }));
    place(here.at);
  };
  field.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(offer, 150);
  });
}

// A form takes pictures from its button, from the clipboard and from a drop. The server answers each one with its row in the form.
for (const add of document.querySelectorAll(".attach")) {
  const input = add.querySelector("input");
  const { form } = input;
  const rows = form.querySelector(".attached");
  const main = form.querySelector("button.main");

  const problem = (text) => {
    const row = document.createElement("li");
    row.className = "problem";
    row.setAttribute("role", "alert");
    row.textContent = text;
    return row;
  };
  const send = async (file, row) => {
    try {
      const answer = await fetch("/posts/pictures", { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: file });
      if (!answer.ok) throw new Error(answer.status);
      const made = document.createElement("template");
      made.innerHTML = await answer.text(); // the server made it, as it makes the form
      row.replaceWith(made.content);
    } catch {
      row.replaceWith(problem(add.dataset.failed));
    }
    main.disabled = rows.querySelector("[aria-busy]") !== null;
  };
  const forget = () => { for (const row of rows.querySelectorAll(".problem")) row.remove(); };
  const take = (files) => {
    forget();
    const free = add.dataset.max - rows.children.length;
    for (const file of files.slice(0, free)) {
      const row = document.createElement("li");
      row.setAttribute("aria-busy", "true");
      rows.append(row);
      main.disabled = true;
      send(file, row);
    }
    if (files.length > free) rows.append(problem(add.dataset.full));
  };
  input.addEventListener("change", () => {
    take([...input.files]);
    input.value = ""; // the form does not send the files a second time
  });
  form.addEventListener("paste", (e) => {
    const { files, types } = e.clipboardData;
    if (!files.length || types.includes("text/plain")) return; // a spreadsheet gives its text and a picture of it
    e.preventDefault();
    take([...files]);
  });
  form.addEventListener("dragover", (e) => {
    if (e.dataTransfer.types.includes("Files")) e.preventDefault();
  });
  form.addEventListener("drop", (e) => {
    if (!e.dataTransfer.files.length) return;
    e.preventDefault();
    take([...e.dataTransfer.files]);
  });
  rows.addEventListener("click", (e) => {
    const button = e.target.closest('button[name="remove"]');
    if (!button) return;
    e.preventDefault();
    button.closest("li").remove();
    forget();
    input.focus();
  });
}

// The button for a poll shows its fields, which are in the form already. Enter goes to the next choice.
for (const ask of document.querySelectorAll(".ask")) {
  const open = ask.form.querySelector('[value="poll"]');
  const close = ask.querySelector('[value="nopoll"]');
  const choices = [...ask.querySelectorAll("textarea")];
  const show = (on) => {
    ask.hidden = ask.disabled = !on;
    open.hidden = on;
    (on ? choices[0] : open).focus();
  };
  open.addEventListener("click", (e) => { e.preventDefault(); show(true); });
  close.addEventListener("click", (e) => { e.preventDefault(); show(false); });
  ask.addEventListener("keydown", (e) => {
    const i = choices.indexOf(e.target);
    if (e.key !== "Enter" || i < 0 || e.isComposing || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    choices[i + 1]?.focus();
  });
}

// A reaction or a vote changes only its own part of the page, which data-part names. When this does not work, the browser sends the form as without a script, and the person sees why.
document.addEventListener("submit", async (e) => {
  const { target: form, submitter } = e;
  if (!form.dataset.part || form.dataset.plain) return;
  e.preventDefault();
  if (form.ariaBusy === "true") return;
  form.ariaBusy = "true";
  try {
    const answer = await fetch(form.action, { method: "POST", headers: { "X-Part": "1" }, body: new URLSearchParams(new FormData(form, submitter)) });
    if (!answer.ok) throw new Error(answer.status);
    const made = document.createElement("template");
    made.innerHTML = await answer.text(); // the server made it, as it makes the row of a page
    const row = made.content.firstElementChild;
    const same = submitter.matches(".count-of") && [...row.querySelectorAll("button.count-of")].find((b) => b.value === submitter.value);
    form.closest(form.dataset.part).replaceWith(row);
    (same || row.querySelector("summary") || row).focus();
  } catch {
    form.dataset.plain = "1";
    form.requestSubmit(submitter);
  }
});

// A passkey signs a person in, or the page for a new one makes it. The browser asks the person, and the form takes the answer to the server. In a browser that cannot do this the form stays hidden.
for (const form of document.querySelectorAll("form.passkey")) {
  if (!window.PublicKeyCredential?.parseCreationOptionsFromJSON) break;
  const { ask, make, failed, known } = form.dataset;
  const button = form.querySelector("button");
  const problem = document.createElement("p");
  problem.className = "problem";
  problem.setAttribute("role", "alert");
  form.hidden = false;
  form.parentElement.querySelector(".old")?.remove();

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    problem.remove();
    button.disabled = true;
    try {
      let made;
      if (make) {
        made = await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(JSON.parse(make)) });
      } else {
        const answer = await fetch(ask, { method: "POST" });
        if (!answer.ok) throw new Error(answer.status);
        made = await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON((await answer.json()).options) });
      }
      form.elements.credential.value = JSON.stringify(made);
      form.submit(); // this one does not come here again
    } catch (err) {
      if (err.name === "NotAllowedError") return; // the person said no
      problem.textContent = err.name === "InvalidStateError" && known ? known : failed;
      form.prepend(problem);
    } finally {
      button.disabled = false;
    }
  });
}

// A picture opens on top of the page. The arrow keys show the others of the same text.
const viewer = document.querySelector(".viewer");
let shown;
const view = (link) => {
  if (!link) return;
  shown = link;
  const small = link.querySelector("img");
  const large = new Image();
  large.alt = small.alt;
  large.src = link.href;
  viewer.querySelector("img")?.remove();
  viewer.append(large);
  if (!viewer.open) viewer.showModal();
};
document.addEventListener("click", (e) => {
  const link = e.target.closest(".pictures a");
  if (!link || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  view(link);
});
viewer.addEventListener("click", () => viewer.close());
viewer.addEventListener("keydown", (e) => {
  const row = shown.closest("li");
  if (e.key === "ArrowRight") view(row.nextElementSibling?.querySelector("a"));
  if (e.key === "ArrowLeft") view(row.previousElementSibling?.querySelector("a"));
});

// A person can go to the main pages with the keyboard. The server writes the keys in "data-press", and a person can switch them off.
const keys = document.querySelector(".key-list");
if (keys) {
  const on = keys.querySelector("input");
  on.checked = localStorage.getItem("keys") !== "off";
  on.addEventListener("change", () => localStorage.setItem("keys", on.checked ? "on" : "off"));
  document.querySelector(".by-key button").addEventListener("click", () => keys.showModal());
  let first = 0;
  document.addEventListener("keydown", (e) => {
    if (!on.checked || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.target.closest("input, textarea, select, dialog")) return;
    const second = first > 0 && e.timeStamp - first < 1500;
    first = !second && e.key === "g" ? e.timeStamp : 0;
    const to = document.querySelector(`[data-press="${CSS.escape((second ? "g " : "") + e.key)}"]`);
    if (to) {
      e.preventDefault();
      to.click();
    } else if (e.key === "j" || e.key === "k") {
      const list = [...document.querySelectorAll("main article.entry")];
      const post = list[Math.max(0, list.indexOf(document.activeElement.closest(".entry")) + (e.key === "j" ? 1 : -1))];
      if (!post) return;
      post.tabIndex = -1;
      post.focus();
    }
  });
}

// The server tells an open page that something changed, and the page asks for it. All pages of the site share one stream: a page that the person can see holds it, and it tells the others. A part of a page listens to the event "live", and the kind "ready" means that it can have missed something.
const stream = document.body.dataset.live;
if (stream) {
  const pages = new BroadcastChannel("live");
  const tell = (detail) => document.dispatchEvent(new CustomEvent("live", { detail }));
  pages.onmessage = (e) => { if (!document.hidden) tell(e.data); };

  let stop, waiting;
  const listen = () => new Promise((done) => {
    let source, timer, wait = 30_000;
    const open = () => {
      source = new EventSource(stream);
      source.onmessage = (e) => {
        wait = 30_000;
        const signal = JSON.parse(e.data);
        tell(signal);
        pages.postMessage(signal);
      };
      source.onerror = () => {
        if (source.readyState !== EventSource.CLOSED) return; // the browser tries again itself
        timer = setTimeout(open, wait * (1 + Math.random()));
        wait = Math.min(2 * wait, 600_000);
      };
    };
    stop = () => {
      stop = undefined;
      clearTimeout(timer);
      source.close();
      done();
    };
    open();
  });
  const take = () => {
    if (document.hidden) {
      waiting?.abort();
      stop?.();
      return;
    }
    if (!navigator.locks) return void listen(); // a site without HTTPS has no locks, so each page has its own stream
    waiting = new AbortController();
    navigator.locks.request("live", { signal: waiting.signal }, listen).catch(() => {}); // the page is hidden again
  };
  document.addEventListener("visibilitychange", () => {
    take();
    if (!document.hidden) tell({ kind: "ready" });
  });
  if (!document.hidden) take();

  // The numbers in the main bar. A page that has just opened has the right ones.
  let busy = false, again = false;
  const badges = async (links) => {
    again = busy;
    if (busy) return;
    busy = true;
    try {
      for (const address of new Set(links.map((a) => a.getAttribute("href")))) {
        const answer = await fetch(`/badge?of=${encodeURIComponent(address)}`);
        if (!answer.ok || answer.redirected) continue; // the person signed out
        const html = await answer.text(); // the server made it, as it makes the bar
        for (const a of links) {
          if (a.getAttribute("href") !== address) continue;
          a.querySelector(".badge")?.remove();
          a.insertAdjacentHTML("beforeend", html);
        }
      }
    } catch {
      // Without a network the old number stays.
    }
    busy = false;
    if (again) badges(links);
  };
  document.addEventListener("live", ({ detail: { kind } }) => {
    const links = [...document.querySelectorAll("a[data-live]")].filter((a) => a.dataset.live === kind || (kind === "ready" && performance.now() > 10_000));
    // Perhaps the open page shows the new thing itself, as a chat does. A moment later the server knows that the reader saw it.
    if (links.length) setTimeout(badges, kind === "ready" ? 0 : 1000, links);
  });
}
