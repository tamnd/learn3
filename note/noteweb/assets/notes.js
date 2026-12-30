// The script of the notes. Each page works without it.

// "Today" is the day where the person is, which can be another one than on the server.
const now = new Date();
const today = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
for (const a of document.querySelectorAll("a[data-today]")) a.href = "/log/" + today;

// A quick note goes to the server, and the person stays on the page and can take it back until they write the next one.
const quick = document.querySelector("form.quick");
if (quick) {
  const field = quick.querySelector("textarea");
  const says = quick.querySelector("[role=status]");
  const put = (words) => {
    field.value = words;
    field.dispatchEvent(new Event("input", { bubbles: true })); // the preview changes too
  };
  const tell = (...what) => says.replaceChildren(...what);

  // The list and the numbers come from the server.
  const show = async () => {
    const answer = await fetch(location.href);
    if (!answer.ok) return;
    const page = new DOMParser().parseFromString(await answer.text(), "text/html");
    for (const part of [".tabs.parts", ".sheets"]) document.querySelector(part).replaceWith(page.querySelector(part));
  };
  // It returns the id of the note, or nothing when the server has not got it.
  const send = async () => {
    if (field.readOnly || !field.value.trim()) return;
    field.readOnly = true;
    try {
      const answer = await fetch(quick.action, { method: "POST", headers: { "X-Part": "saved" }, body: new URLSearchParams(new FormData(quick)) });
      const got = await answer.json();
      if (got.id) return got.id;
      tell(got.problem);
    } catch {
      tell(quick.dataset.lost);
    } finally {
      field.readOnly = false;
    }
  };

  field.addEventListener("input", () => tell());
  quick.addEventListener("submit", async (e) => {
    e.preventDefault();
    const words = field.value;
    const id = await send();
    if (!id) return;
    put("");
    const back = Object.assign(document.createElement("button"), { type: "button", textContent: quick.dataset.back });
    back.onclick = async () => {
      back.disabled = true;
      try {
        if (!(await fetch(`/notes/${id}/delete`, { method: "POST" })).ok) throw new Error();
        put(words);
        field.focus();
        await show();
      } catch {
        back.disabled = false;
      }
    };
    tell(quick.dataset.saved, back);
    await show().catch(() => {});
  });
  // The words that are there already go to the page with more room.
  quick.querySelector("a.button").addEventListener("click", async (e) => {
    if (!field.value.trim() || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    const id = await send();
    if (id) location.assign(`/notes/${id}/edit`);
  });
}

// A click on the text of a note begins to write there. A person who selects words, or who only closes a menu, stays on the page.
const note = document.querySelector("article[data-edit]");
let going;
const text = note?.querySelector(".text.paper");
text?.addEventListener("click", (e) => {
  clearTimeout(going);
  if (e.detail > 1 || text.contains(e.target.closest("a, button, summary, input, [tabindex]")) || document.querySelector("details.menu[open]")) return;
  const at = document.caretPositionFromPoint?.(e.clientX, e.clientY);
  going = setTimeout(() => {
    if (!getSelection().isCollapsed) return;
    // The editor looks for these words in the source of the text. A click beside the words has none.
    const words = at?.offsetNode?.nodeType === Node.TEXT_NODE ? at.offsetNode.data : "";
    sessionStorage.setItem("write-at", JSON.stringify(words ? [words.slice(0, at.offset), words.slice(at.offset)] : ["", ""]));
    location.assign(note.dataset.edit);
  }, 300);
});

// The editor puts the caret where the person clicked in the finished text. The words around the click are in the source too, when there is no sign between them. Without words it is the end.
const source = document.querySelector("form.writing textarea[name=text]");
const kept = source?.form.dataset.id && sessionStorage.getItem("write-at");
if (kept) {
  sessionStorage.removeItem("write-at");
  const [before, after] = JSON.parse(kept);
  let at = before + after ? 0 : source.value.length;
  for (const [a, b] of [[60, 30], [25, 10], [12, 0], [0, 12]]) {
    const start = before.slice(-a || before.length).trimStart(), words = start + after.slice(0, b);
    const found = words.trim() ? source.value.indexOf(words) : -1;
    if (found < 0) continue;
    at = found + start.length;
    break;
  }
  source.setSelectionRange(at, at);
  source.focus();
}
