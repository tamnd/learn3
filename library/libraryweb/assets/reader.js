// The script of the reader. Each page works without it.

// Another language or theme opens at the same place: at the last theorem, figure or equation that starts above the middle of the window.
for (const look of document.querySelectorAll('form[action="/look"]')) {
  look.addEventListener("submit", () => {
    let place = "";
    for (const block of document.querySelectorAll(".text.book .block[id], .text.book .display[id]")) {
      if (block.getBoundingClientRect().top > innerHeight / 2) break;
      place = block.id;
    }
    if (scrollY > innerHeight / 4 && place) look.elements.back.value = location.pathname + "#" + place;
  });
}
