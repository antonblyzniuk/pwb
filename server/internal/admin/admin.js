// The website's theme (or the system's), before the page is drawn.
const saved = localStorage.getItem("theme");
document.documentElement.dataset.theme = saved || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");

addEventListener("DOMContentLoaded", () => {
  // Select all rows of a list; shift-click selects a range.
  const all = document.querySelector("[data-all]");
  const boxes = [...document.querySelectorAll('tbody input[name="id"]')];
  let last = null;
  all?.addEventListener("change", () => boxes.forEach((box) => (box.checked = all.checked)));
  boxes.forEach((box, i) =>
    box.addEventListener("click", (event) => {
      if (event.shiftKey && last !== null) {
        const [from, to] = [Math.min(last, i), Math.max(last, i)];
        for (let k = from; k <= to; k++) boxes[k].checked = box.checked;
      }
      last = i;
    }),
  );

  // "+ Add" copies the list's empty row and gives the copy the next number.
  addEventListener("click", (event) => {
    // A row that was never saved is simply taken away.
    const row = event.target.matches(".delete input") && event.target.closest(".item");
    if (row && !row.querySelector("input[type=hidden]").value) return row.remove();
    const button = event.target.closest("[data-add]");
    if (!button) return;
    const template = button.previousElementSibling;
    template.insertAdjacentHTML("beforebegin", template.innerHTML.replaceAll(button.dataset.add, button.dataset.next++));
    template.previousElementSibling.querySelector("input:not([type=hidden]), select, textarea").focus();
  });
});
