// The sheet for sharing. A link to it opens it above the page. Without this script the link leads to a page with the same content.

const escape = (s) => encodeURIComponent(s);

// live makes the buttons work and keeps the links in step with the text of the person.
const live = (root) => {
  const { url } = root.dataset, text = root.querySelector("textarea");
  const fill = () => {
    const words = text.value.trim();
    for (const a of root.querySelectorAll("[data-to]")) a.href = (words ? a.dataset.to : a.dataset.to.replace("{text}%0A", "")).replace("{text}", () => escape(words)).replace("{url}", () => escape(url));
  };
  text.addEventListener("input", fill);
  fill();

  const take = root.querySelector(".take"), says = take.lastElementChild, old = says.textContent;
  take.hidden = !navigator.clipboard;
  take.onclick = async () => {
    await navigator.clipboard.writeText(url);
    says.textContent = take.dataset.copied;
    setTimeout(() => says.textContent = old, 2000);
  };

  const device = root.querySelector(".device");
  device.hidden = !navigator.share;
  if (matchMedia("(pointer: coarse)").matches && navigator.share) {
    device.classList.add("main");
    take.classList.remove("main");
  }
  device.onclick = async () => {
    const all = { text: text.value.trim(), url };
    try {
      const shot = root.querySelector(".shot");
      if (shot) {
        const files = [new File([await (await fetch(shot.src)).blob()], "learn3.png", { type: "image/png" })];
        if (navigator.canShare?.({ ...all, files })) all.files = files;
      }
      await navigator.share(all);
    } catch {} // the person closed the window of the system
  };
};

const page = document.querySelector("main .sharing");
if (page) live(page);

let sheet;
addEventListener("click", async (e) => {
  const a = e.target.closest?.('a[href^="/share?"]');
  if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  const answer = await fetch(a.href, { headers: { "X-Part": "1" } }).catch(() => null);
  if (!answer?.ok) return location.assign(a.href);
  const html = await answer.text();
  const own = a.closest(".sharing"), words = own?.querySelector("textarea").value;
  if (!sheet) {
    sheet = document.createElement("dialog");
    sheet.className = "share-sheet";
    sheet.setAttribute("aria-labelledby", "sharing");
    sheet.addEventListener("click", (e) => e.target === sheet && sheet.close());
    document.body.append(sheet);
  }
  const box = own && !sheet.contains(own) ? own.parentElement : sheet;
  box.innerHTML = html; // the server made it, as it makes the page
  const root = box.querySelector(".sharing");
  if (own) root.querySelector("textarea").value = words; // another shape of the picture keeps the text
  live(root);
  if (box !== sheet) return;
  root.querySelector("form[method=dialog]").hidden = false;
  if (!sheet.open) sheet.showModal();
  root.querySelector(own ? ".tabs [aria-current]" : ".main:not([hidden])")?.focus({ preventScroll: true });
});
