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
