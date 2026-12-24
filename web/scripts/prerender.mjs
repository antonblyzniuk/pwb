/** The pages that a guest sees first are finished in the build: the browser shows them before any
 * code has run. */
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

import { build } from "vite";

const out = "node_modules/.prerender";
await build({ logLevel: "warn", publicDir: false, build: { ssr: "src/prerender.tsx", outDir: out, emptyOutDir: true } });
const { finished } = await import(pathToFileURL(resolve(out, "prerender.js")));

const shell = readFileSync("dist/index.html", "utf8");
const root = '<div id="root"></div>';
if (!shell.includes(root)) throw new Error("prerender: no place for the page");
for (const [address, name] of Object.entries({ "/": "landing", "/login": "login", "/register": "register" })) {
  const html = await finished(address);
  writeFileSync(`dist/${name}.html`, shell.replace(root, () => `<div id="root" data-page="${address}">${html}</div>`));
}
rmSync(out, { recursive: true });
