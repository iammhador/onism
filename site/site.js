// The product page's small helpers. Without them the page still reads well.
(() => {
  "use strict";
  // A row shows its own picture.
  for (const box of document.querySelectorAll(".switch")) {
    const rows = [...box.querySelectorAll(".row")];
    box.classList.add("js");
    const tall = () => { // the box is as high as its picture, also when the text is shorter
      const f = box.querySelector(".row.on figure");
      box.style.minHeight = getComputedStyle(f).position === "absolute" ? f.offsetHeight + "px" : "";
    };
    for (const row of rows) row.querySelector("button").addEventListener("click", (e) => {
      const was = e.currentTarget.getBoundingClientRect().top;
      for (const r of rows) {
        r.classList.toggle("on", r === row);
        r.querySelector("button").setAttribute("aria-expanded", String(r === row));
      }
      tall();
      scrollBy({ top: e.currentTarget.getBoundingClientRect().top - was, behavior: "instant" }); // what you pressed stays where it is
    });
    addEventListener("resize", tall);
    tall();
  }

  // The app itself, in the place of its picture. Only when asked: it is 5 MB.
  const start = document.getElementById("start"), win = document.getElementById("window");
  if (innerWidth > 900) {
    start.hidden = false;
    document.getElementById("start-text").firstChild.textContent = "The real app with made-up data, about 5 MB. Nothing you type is saved. Or ";
    const a = document.querySelector("#start-text a");
    a.textContent = "open the demo in its own page";
    a.nextSibling.textContent = ".";
    start.addEventListener("click", () => {
      const f = document.createElement("iframe");
      f.src = "demo/";
      f.title = "ONISM with made-up data";
      f.addEventListener("load", () => f.focus());
      win.replaceChildren(f);
      start.remove();
    });
  }

  for (const b of document.querySelectorAll(".copy")) {
    b.hidden = false;
    b.addEventListener("click", async () => {
      try { await navigator.clipboard.writeText(b.previousElementSibling.textContent.trim()); b.textContent = "Copied"; } catch { getSelection().selectAllChildren(b.previousElementSibling); b.textContent = "Press Ctrl+C"; }
      setTimeout(() => { b.textContent = "Copy"; }, 1800);
    });
  }
})();
