/** The styles and the script of the public CV pages. The server puts them into the HTML, so every
 * template gets only the styles that it uses. The templates are the server's (internal/web/cv). */
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";

import autoprefixer from "autoprefixer";
import { transform } from "lightningcss";
import postcss from "postcss";
import tailwind from "tailwindcss";
import { build } from "vite";

import config from "../tailwind.config.js";

const server = process.env.SERVER_WEB ?? "../server/internal/web";
mkdirSync("dist/cv", { recursive: true });

const source = ["src/fonts-inter.css", "src/styles.css"].map((f) => readFileSync(f, "utf8")).join("");
const targets = { edge: 88 << 16, firefox: 78 << 16, chrome: 87 << 16, safari: 14 << 16 };
const used = (css) => {
  const animations = new Set([...css.matchAll(/animation:\s*([\w-]+)/g)].map((m) => m[1]));
  return css.replace(/@keyframes ([\w-]+)\s*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g, (all, name) => (animations.has(name) ? all : ""));
};
for (const name of ["classic", "modern", "minimal", "missing"]) {
  const content = [`${server}/cv/${name}.html`];
  if (name === "modern") content.push(`${server}/cv.go`); // the colours of the skills
  const { css } = await postcss([tailwind({ ...config, content }), autoprefixer]).process(source, { from: undefined });
  const { code } = transform({ filename: "cv.css", code: Buffer.from(used(css)), minify: true, targets });
  writeFileSync(`dist/cv/${name}.css`, code);
}

for (const [entry, name] of [["src/cv.ts", "cv"], ["src/theme.js", "theme"]]) {
  const [{ output }] = await build({
    configFile: false,
    logLevel: "warn",
    publicDir: false,
    build: { write: false, target: ["es2020", "edge88", "firefox78", "chrome87", "safari14"], lib: { entry, formats: ["iife"], name: "cv" } },
  });
  writeFileSync(`dist/cv/${name}.js`, output[0].code.trim());
}
