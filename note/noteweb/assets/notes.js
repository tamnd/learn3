// The script of the notes. Each page works without it.

// "Today" is the day where the person is, which can be another one than on the server.
const now = new Date();
const today = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
for (const a of document.querySelectorAll("a[data-today]")) a.href = "/log/" + today;

// The new link is on the page only once, so one button copies it.
for (const b of document.querySelectorAll("button[data-copy]")) {
  if (!navigator.clipboard) continue; // the person can still select the address
  b.hidden = false;
  b.onclick = async () => {
    await navigator.clipboard.writeText(b.dataset.copy);
    b.textContent = b.dataset.done;
  };
}
