// The script for notes on the words of a book. Without it, the notes of the page are in a list below the text.

const list = document.querySelector(".margin");
const book = document.querySelector("article .text.book");
const form = document.querySelector(".new-scrap");
const slip = document.querySelector(".open-scrap");
const pill = document.querySelector(".choose"); // what a person can do with the words that they selected
const maxQuote = 1000, around = 40;

// read makes one text from the words of the page, and says for each character where it is. A formula is its TeX between dollar signs, and it stays in one piece. So the text is the same when the page looks different.
const read = (root) => {
  let text = "";
  const at = []; // a node, and the character in it. A formula has no character
  const add = (words, node, i) => {
    text += words;
    for (let k = 0; k < words.length; k++) at.push([node, i]);
  };
  const walk = (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      for (let i = 0; i < node.length; i++) {
        const c = node.data[i];
        if (/\s/.test(c)) {
          if (text && !text.endsWith(" ")) add(" ", node, i);
        } else add(c === "$" || c === "\\" ? "\\" + c : c, node, i);
      }
    } else if (node.localName === "math") {
      const tex = (node.querySelector("annotation") ?? node).textContent.replace(/\s+/g, " ").trim();
      // A formula can have words with a formula in them. The other form of the signs keeps it in one piece.
      let inside = false;
      add("$" + tex.replace(/\\.|\$/g, (s) => (s === "$" ? ((inside = !inside) ? "\\(" : "\\)") : s)) + "$", node, -1);
    } else if (node.nodeType === Node.ELEMENT_NODE && !node.matches(".more, .answer")) {
      for (const child of node.childNodes) walk(child);
    }
  };
  walk(root);
  return { text, at };
};

let words; // the text does not change while the page is open, so one time is enough
const page = () => (words ??= read(book));

const element = (node) => (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement);
const block = (id) => (id ? document.getElementById(id) : null);

// part returns the start and the end of a block in the text of the page.
const part = (box) => {
  const { text, at } = page();
  if (!box) return [0, text.length];
  const start = at.findIndex(([node]) => box.contains(node));
  const end = at.findLastIndex(([node]) => box.contains(node));
  return start < 0 ? [0, 0] : [start, end + 1];
};

const range = (start, end) => {
  const { at } = page();
  const r = document.createRange();
  const [first, i] = at[start], [last, k] = at[end - 1];
  if (i < 0) r.setStartBefore(first);
  else r.setStart(first, i);
  if (k < 0) r.setEndAfter(last);
  else r.setEnd(last, k + 1);
  return r;
};

// The words before and after say which place it is when the same words are there more than once.
const alike = (a, b) => {
  let n = 0;
  while (n < Math.min(a.length, b.length) && a[n] === b[n]) n++;
  return n;
};
const back = (s) => [...s].reverse().join("");

const exact = (text, { quote, before, after }, from, to) => {
  let best = null, most = -1;
  for (let i = text.indexOf(quote, from); i >= 0 && i + quote.length <= to; i = text.indexOf(quote, i + 1)) {
    const end = i + quote.length;
    const n = alike(back(before), back(text.slice(Math.max(0, i - around), i))) + alike(after, text.slice(end, end + around));
    if (n > most) [best, most] = [[i, end], n];
  }
  return best;
};

// near finds the part of a block that needs the fewest changes to become the quote. A new edition can correct some words, and the note stays at them.
const near = (text, quote, from, to) => {
  const most = Math.floor(quote.length / 4);
  if (quote.length < 8 || to - from < quote.length - most) return null;
  // One line of the table for each character of the quote. It has the number of changes, and where the part starts.
  let cost = new Uint16Array(to - from + 1), start = Uint32Array.from(cost, (_, k) => k);
  for (let i = 1; i <= quote.length; i++) {
    const c = new Uint16Array(cost.length), s = new Uint32Array(cost.length);
    c[0] = i;
    for (let k = 1; k < cost.length; k++) {
      const swap = cost[k - 1] + (quote[i - 1] === text[from + k - 1] ? 0 : 1);
      c[k] = Math.min(swap, cost[k] + 1, c[k - 1] + 1);
      s[k] = c[k] === swap ? start[k - 1] : c[k] === cost[k] + 1 ? start[k] : s[k - 1];
    }
    [cost, start] = [c, s];
  }
  const end = cost.indexOf(Math.min(...cost));
  return cost[end] <= most && start[end] < end ? [from + start[end], from + end] : null;
};

// find returns the range of the words of a note, or null.
const find = (note) => {
  const { text } = page();
  const box = block(note.block);
  const [from, to] = part(box);
  const got = exact(text, note, from, to) ?? (box && exact(text, note, 0, text.length)) ?? near(text, note.quote, from, to);
  return got && range(...got);
};

const shown = new Map(); // from the line of a note to the range of its words
const marker = globalThis.Highlight ? new Highlight() : null;
if (marker) CSS.highlights.set("notes", marker);

// put shows a note at its words. A note whose words are not there gets a button at the head of its block.
const put = (line) => {
  const note = line.dataset;
  const same = note.lang === book.lang;
  const words = note.quote && same && marker ? find(note) : null;
  if (words) {
    shown.set(line, words);
    marker.add(words);
  } else {
    line.querySelector(".changed").hidden = !(note.quote && same && marker);
    button(line);
  }
  line.querySelector(".there")?.addEventListener("click", (e) => {
    if (!words) return;
    e.preventDefault();
    element(words.startContainer).scrollIntoView({ block: "center" });
  });
  line.querySelector(".does form").addEventListener("submit", (e) => {
    e.preventDefault();
    remove(line);
  });
};

const button = (line) => {
  const box = block(line.dataset.block);
  const head = box?.querySelector(":scope > p > .head, :scope > .head, :scope > * > .head");
  if (!head) return;
  let more = box.querySelector(".more");
  if (!more) {
    more = document.createElement("span");
    more.className = "more";
    head.after(more);
  }
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = form.dataset.mark;
  b.addEventListener("click", () => open([line], b.getBoundingClientRect()));
  more.prepend(b);
  line.button = b;
};

const remove = async (line) => {
  const { action } = line.querySelector(".does form");
  try {
    const answer = await fetch(action, { method: "POST" });
    if (!answer.ok) throw new Error(answer.status);
  } catch {
    return line.querySelector(".does form").submit();
  }
  if (shown.has(line)) marker.delete(shown.get(line));
  shown.delete(line);
  if (line.button?.parentElement.children.length === 1) line.button.parentElement.remove();
  line.button?.remove();
  line.remove();
  list.hidden = !list.querySelector("li");
  slip.hidePopover();
};

// at puts a box below a place of the page, or above it when there is more space.
const at = (box, rect) => {
  box.showPopover();
  const { offsetWidth: width, offsetHeight: height } = box;
  const wide = document.documentElement.clientWidth;
  const left = Math.max(8, Math.min(rect.left + rect.width / 2 - width / 2, wide - width - 8));
  const above = rect.bottom + 8 + height > innerHeight && rect.top - 8 - height > 0;
  box.style.left = `${left + scrollX}px`;
  box.style.top = `${(above ? rect.top - 8 - height : rect.bottom + 8) + scrollY}px`;
};

const open = (lines, rect) => {
  slip.replaceChildren(...lines.map((line) => {
    const copy = document.createElement("div");
    copy.className = "scrap";
    copy.append(...[...line.cloneNode(true).children].filter((x) => x.localName !== "blockquote"));
    copy.querySelector(".there")?.remove();
    copy.querySelector("form").addEventListener("submit", (e) => {
      e.preventDefault();
      remove(line);
    });
    return copy;
  }));
  at(slip, rect);
};

// A click on the marked words opens their notes. A link in the words still works.
book?.addEventListener("click", (e) => {
  if (e.target.closest("a, button, summary") || !getSelection().isCollapsed) return;
  let place;
  const lines = [...shown].filter(([, words]) => {
    const rect = [...words.getClientRects()].find((r) => e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom);
    place ??= rect;
    return rect;
  }).map(([line]) => line);
  if (lines.length) open(lines, place);
});

// chosen returns what the person selected: the words as a quote, and the smallest block that has all of them.
const chosen = () => {
  const selection = getSelection();
  if (!selection.rangeCount || selection.isCollapsed) return null;
  const r = selection.getRangeAt(0);
  if (!book.contains(element(r.startContainer)) && !r.intersectsNode(book)) return null;
  const { text, at } = page();
  let start = -1, end = 0, last, inside = false;
  for (const [i, [node, k]] of at.entries()) {
    if (node !== last) [last, inside] = [node, r.intersectsNode(node)];
    if (!inside || (node === r.startContainer && k < r.startOffset) || (node === r.endContainer && k >= r.endOffset)) continue;
    if (start < 0) start = i;
    end = i + 1;
  }
  if (start < 0) return null;
  while (text[start] === " ") start++;
  while (text[end - 1] === " ") end--;
  if (end <= start) return null;
  const long = end - start > maxQuote;
  if (long) {
    // The cut is before a word or a formula, and not in one.
    end = start + maxQuote;
    if (at[end][1] < 0) while (end > start && at[end - 1][0] === at[end][0]) end--;
    else while (end > start && text[end] !== " " && at[end - 1][1] >= 0) end--;
    if (end <= start) return null;
  }
  let box = element(at[start][0]).closest(".block[id]");
  while (box && !box.contains(at[end - 1][0])) box = box.parentElement.closest(".block[id]");
  return {
    long, range: range(start, end), block: box && book.contains(box) ? box.id : "",
    quote: text.slice(start, end), before: text.slice(Math.max(0, start - around), start), after: text.slice(end, end + around),
  };
};

if (pill && book && pill.showPopover) {
  let timer, choice;
  const problem = form.querySelector(".bad");
  const tell = (words) => {
    problem.textContent = words;
    problem.hidden = !words;
  };
  const text = form.elements.text;
  const card = pill.querySelector(".make-card"); // the site does not always have it

  document.addEventListener("selectionchange", () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      if (form.matches(":popover-open")) return;
      const next = chosen();
      if (!next) return pill.hidePopover();
      choice = next;
      for (const link of pill.querySelectorAll(".tell")) {
        const to = new URL(link.href);
        for (const [name, value] of [["block", choice.block], ["quote", choice.quote], ["lang", book.lang]]) to.searchParams.set(name, value);
        link.href = to;
      }
      if (card) card.hidden = !block(choice.block)?.matches('[data-kind="definition"], [data-kind="theorem"]');
      const rects = choice.range.getClientRects();
      at(pill, rects[rects.length - 1] ?? choice.range.getBoundingClientRect());
    }, 200);
  });
  pill.addEventListener("pointerdown", (e) => e.preventDefault()); // the words stay selected
  pill.querySelector(".write-note").addEventListener("click", () => {
    pill.hidePopover();
    const copy = choice.range.cloneContents();
    for (const x of copy.querySelectorAll(".more, .answer")) x.remove();
    for (const x of copy.querySelectorAll("[id]")) x.removeAttribute("id");
    for (const x of copy.querySelectorAll("a")) x.replaceWith(...x.childNodes);
    form.querySelector("blockquote").replaceChildren(copy);
    tell(choice.long ? form.dataset.long : "");
    at(form, choice.range.getBoundingClientRect());
    text.focus({ preventScroll: true });
  });
  // The words alone are a note too, and they need no form.
  pill.querySelector(".mark-words").addEventListener("click", async () => {
    pill.hidePopover();
    const draft = text.value;
    text.value = "";
    if (!(await send())) at(form, choice.range.getBoundingClientRect());
    text.value = draft;
  });
  card?.addEventListener("click", async () => {
    const words = card.querySelector("span"), old = words.textContent;
    const subject = form.elements.page.value.replace(/^section:|\/.*/g, "");
    try {
      const answer = await fetch(card.dataset.to, { method: "POST", body: new URLSearchParams({ source: `stmt:${subject}/${choice.block}`, back: location.pathname }) });
      if (!answer.ok) throw new Error(answer.status);
      words.textContent = card.dataset.done;
    } catch {
      words.textContent = form.dataset.lost;
    }
    setTimeout(() => {
      words.textContent = old;
      pill.hidePopover();
    }, 1500);
  });
  form.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) form.requestSubmit();
  });

  let busy = false;
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (await send()) text.value = "";
  });
  const send = async () => {
    if (busy) return false;
    busy = true;
    for (const name of ["block", "quote", "before", "after"]) form.elements[name].value = choice[name];
    form.elements.lang.value = book.lang;
    try {
      const answer = await fetch(form.action, { method: "POST", headers: { "X-Part": "1" }, body: new URLSearchParams(new FormData(form)) });
      if (answer.status === 422) {
        tell((await answer.json()).problem);
        return false;
      }
      if (!answer.ok) throw new Error(answer.status);
      const made = document.createElement("template");
      made.innerHTML = await answer.text(); // the server made it, as it makes the list
      const line = made.content.firstElementChild;
      list.querySelector("ul").append(line);
      list.hidden = false;
      put(line);
      form.hidePopover();
      getSelection().empty();
      return true;
    } catch {
      tell(form.dataset.lost);
      return false;
    } finally {
      busy = false;
    }
  };
}

if (book && form) for (const line of list.querySelectorAll("li")) put(line);
