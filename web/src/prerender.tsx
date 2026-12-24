/** Only for the build: a page as HTML (scripts/prerender.mjs). */
import { renderToString } from "preact-render-to-string";

import { App } from "./App";
import { route } from "./routes";

export async function finished(pathname: string) {
  Object.assign(globalThis, { location: { pathname } });
  await route(pathname, false).page!.load();
  return renderToString(<App />);
}
