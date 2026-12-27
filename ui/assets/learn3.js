// The script of the shell. Each page works without it.

// A time says how long ago it was. The title gives the full time where the reader is.
const full = new Intl.DateTimeFormat(document.documentElement.lang, { dateStyle: "long", timeStyle: "short" });
for (const t of document.querySelectorAll("time[datetime]")) t.title = full.format(new Date(t.dateTime));

// The two choices at the end of the page work at once, so the button is not necessary.
const look = document.querySelector('form[action="/look"]');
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
    if (sent) e.preventDefault(); // a second click does not send the text again
    sent = true;
  });
  addEventListener("pageshow", () => { sent = false; });
  changed();
  if (location.hash === "#" + field.id) field.focus();
}
