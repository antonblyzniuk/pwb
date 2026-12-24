import autoprefixer from "autoprefixer";
import tailwind from "tailwindcss";
import { defineConfig } from "vite";

import { preload } from "./scripts/preload.ts";

export default defineConfig({
  plugins: [preload()],
  oxc: { jsx: { runtime: "automatic", importSource: "preact" } },
  css: { postcss: { plugins: [tailwind(), autoprefixer()] } },
  server: { port: 5173, proxy: { "/api": "http://localhost:8000" } },
  build: {
    // The browsers that the website has always supported
    target: ["es2020", "edge88", "firefox78", "chrome87", "safari14"],
    modulePreload: { polyfill: false },
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            // What several pages use: one small file, not one for every combination of pages. The
            // big parts of the editor stay out, because most pages need none of them.
            { name: "shared", minShareCount: 2, test: /\/src\/(?!components\/(pwbunit|ui\/JsonCodeEditor))/ },
          ],
        },
      },
    },
  },
});
