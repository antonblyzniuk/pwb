import type { Plugin, Rolldown } from "vite";

/** Which page an address shows, as src/routes.ts decides it. */
const OPEN = { "^/$": "LandingPage", "^/docs/?$": "DocsPage" };
const GUEST = { "^/register/?$": "RegisterPage", "": "LoginPage" };
const SIGNED_IN = {
  "^/dashboard/profile/?$": "ProfilePage",
  "^/dashboard/pwbunits/new/?$": "PWBUnitCreatePage",
  "^/dashboard/pwbunits/import/?$": "PWBUnitImportPage",
  "^/dashboard/pwbunits/[^/]+/edit/?$": "PWBUnitEditPage",
  "^/dashboard/pwbunits/[^/]+/edit-json/?$": "PWBUnitJsonEditPage",
  "^/dashboard/analytics/?$": "AnalyticsPage",
  "^/dashboard/plans/?$": "PlansPage",
  "^/dashboard/api-keys/?$": "ApiKeysPage",
  "": "DashboardPage",
};

/** The files that an address needs are known before any code runs. This writes a small script into
 * index.html that makes the browser load them all together, instead of finding them one after
 * another. */
export function preload(): Plugin {
  return {
    name: "preload",
    apply: (_, { command, isSsrBuild }) => command === "build" && !isSsrBuild,
    transformIndexHtml: {
      order: "post",
      handler(html, { bundle }) {
        const chunks = Object.values(bundle ?? {}).filter((f): f is Rolldown.OutputChunk => f.type === "chunk");
        const main = chunks.find((c) => c.isEntry)!;
        /** The file of a page, with everything it imports that the main file doesn't. */
        const code = (page: string) => {
          const chunk = chunks.find((c) => c.facadeModuleId?.endsWith(`/pages/${page}.tsx`));
          if (!chunk) throw new Error(`preload: nothing was built from ${page}`);
          const all = new Set([chunk.fileName]);
          for (const name of all) {
            for (const next of chunks.find((c) => c.fileName === name)?.imports ?? []) all.add(next);
          }
          return [...all].filter((name) => name !== main.fileName && !main.imports.includes(name));
        };
        const groups = [OPEN, GUEST, SIGNED_IN].map((group) =>
          Object.entries(group).map(([address, page]) => [address, code(page)] as const),
        );
        const known = [OPEN, GUEST, SIGNED_IN].flatMap((group) => Object.values(group));
        for (const { facadeModuleId } of chunks) {
          const page = facadeModuleId?.match(/\/pages\/(\w+)\.tsx$/)?.[1];
          if (page && !known.includes(page)) throw new Error(`preload: ${page} is not listed`);
        }
        // Before the styles: a script after them would wait until they are there.
        const script = `<script>(${run})(${JSON.stringify(groups)})</script>`;
        return html.replace('<script type="module"', () => `${script}\n    <script type="module"`);
      },
    },
  };
}

type Group = (readonly [string, string[]])[];

/** Runs in the browser, before everything else. */
function run([open, guest, signedIn]: Group[]) {
  try {
    const user = localStorage.access_token && localStorage.refresh_token;
    for (const [address, files] of [...open, ...(user ? signedIn : guest)]) {
      if (!new RegExp(address, "i").test(location.pathname)) continue;
      for (const file of files) {
        const link = document.createElement("link");
        link.rel = "modulepreload";
        link.href = `/${file}`;
        document.head.append(link);
      }
      break;
    }
  } catch {
    // Without it everything loads as well, only later.
  }
}
