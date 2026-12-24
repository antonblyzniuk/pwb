/** The script of a public CV, which comes complete from the server (server/internal/web/cv.go).
 * It is a part of the HTML, so it has to stay small. */
import { trackVisit } from "./visit";

for (const button of document.querySelectorAll<HTMLElement>("[data-to]")) {
  button.onclick = () =>
    document.getElementById(button.dataset.to!)?.scrollIntoView({ behavior: "smooth" });
}

// "8+ years" counts to the visitor's year, which around New Year isn't the server's.
const years = document.querySelector<HTMLElement>("[data-since]");
if (years) years.textContent = `${new Date().getFullYear() - Number(years.dataset.since)}+`;

// Pictures further down load when everything else is there, not when they come into sight: they have
// to be there for printing.
addEventListener("load", () => {
  for (const image of document.images) image.loading = "eager";
});

trackVisit(document.body.dataset.unit!, (path, body) => {
  void fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    keepalive: true,
  }).catch(() => {});
});
