/** The last step of the build: compresses every text file in dist as far as it goes and drops the
 * plain copy. The server (server/internal/web/static.go) sends these files as they are, so nothing
 * is compressed while someone waits. Two kinds stay plain, because the server still writes
 * something into them when it starts: the HTML, and the parts of the public CV pages (dist/cv). */
import { readdirSync, readFileSync, statSync, unlinkSync, writeFileSync } from "node:fs";
import { extname, join } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const TEXT = new Set([".js", ".css", ".svg"]);
let before = 0;
let after = 0;

for (const name of readdirSync("dist", { recursive: true })) {
  const file = join("dist", name);
  if (!statSync(file).isFile() || !TEXT.has(extname(file)) || /^cv\b/.test(name)) continue;
  const plain = readFileSync(file);
  const br = brotliCompressSync(plain, {
    params: {
      [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY,
      [constants.BROTLI_PARAM_MODE]: constants.BROTLI_MODE_TEXT,
      [constants.BROTLI_PARAM_SIZE_HINT]: plain.length,
    },
  });
  writeFileSync(`${file}.br`, br);
  writeFileSync(`${file}.gz`, gzipSync(plain, { level: 9 }));
  unlinkSync(file);
  before += plain.length;
  after += br.length;
}
console.log(`compressed ${Math.round(before / 1024)} KB to ${Math.round(after / 1024)} KB`);
