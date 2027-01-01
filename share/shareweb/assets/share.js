// The sheet for sharing. A link to it opens it above the page. Without this script the link leads to a page with the same content.

const escape = (s) => encodeURIComponent(s);

// live makes the buttons work and keeps the links in step with the text of the person.
const live = (root) => {
  const { url } = root.dataset, text = root.querySelector("textarea");
  if (!text) return choose(root.querySelector(".choose"));
  const fill = () => {
    const words = text.value.trim();
    for (const a of root.querySelectorAll("[data-to]")) a.href = (words ? a.dataset.to : a.dataset.to.replace("{text}%0A", "")).replace("{text}", () => escape(words)).replace("{url}", () => escape(url));
  };
  text.addEventListener("input", fill);
  fill();

  root.querySelector(".frame-code")?.addEventListener("focus", (e) => e.target.select());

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

// choose shows the picture of a card again after each choice, and puts the sheet with the link in the place of the form.
const choose = (form) => {
  const fields = () => new URLSearchParams(new FormData(form));
  form.addEventListener("change", async (e) => {
    const { name } = e.target;
    await put(`${form.action}?${fields()}`, form, `[name="${name}"]:not([type=hidden])`);
  });
  form.addEventListener("submit", async (e) => {
    if (e.submitter?.formMethod === "get") return;
    e.preventDefault();
    if (!await put(form.action, form, ".main:not([hidden])", { method: "POST", body: fields() })) form.submit(); // the page says what is wrong
  });
};

let sheet;

// put gets a sheet and shows it: in the place of the one that has the element, or else above the page. It returns false when the server has none.
const put = async (address, from, focus, init) => {
  const answer = await fetch(address, { ...init, headers: { "X-Part": "1" } }).catch(() => null);
  if (!answer?.ok) return false;
  const html = await answer.text();
  const own = from.closest(".sharing"), words = own?.querySelector("textarea")?.value;
  if (!sheet) {
    sheet = document.createElement("dialog");
    sheet.className = "share-sheet";
    sheet.setAttribute("aria-labelledby", "sharing");
    sheet.addEventListener("click", (e) => e.target === sheet && sheet.close());
    document.body.append(sheet);
  }
  const box = own && !sheet.contains(own) ? own.parentElement : sheet;
  box.innerHTML = html; // the server made it, as it makes the page
  const root = box.querySelector(".sharing"), text = root.querySelector("textarea");
  if (text && words !== undefined) text.value = words; // another shape of the picture keeps the text
  live(root);
  if (box === sheet) {
    root.querySelector("form[method=dialog]").hidden = false;
    if (!sheet.open) sheet.showModal();
  }
  root.querySelector(focus)?.focus({ preventScroll: true });
  return true;
};

const page = document.querySelector("main .sharing");
if (page) live(page);

addEventListener("click", async (e) => {
  const a = e.target.closest?.('a[href^="/share?"], a[href^="/share/card?"], a[href^="/s/"][href*="/share"], a[href^="/join/"][href*="/share"]');
  if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  if (!await put(a.href, a, a.closest(".sharing .tabs") ? ".tabs [aria-current]" : ".main:not([hidden])")) location.assign(a.href);
});

// The button of a group that makes an invite shows its sheet at once.
addEventListener("submit", async (e) => {
  const form = e.target;
  if (e.defaultPrevented || !form.action.endsWith("/invites/share")) return;
  e.preventDefault();
  if (!await put(form.action, form, ".main:not([hidden])", { method: "POST" })) form.submit();
});
