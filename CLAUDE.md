# PWB: how it is built, and why

One Go program (`server/`) replaced Django, nginx and the React app. It must behave exactly like
them: other websites use the API, and existing passwords, tokens and API keys stay valid.

## Commands

See README.md. `server/test.sh` before every commit; it takes about 10 seconds.

## The server (`server/internal/`)

| Package | What |
|---|---|
| `core` | settings, database, routes, answers, rate limits, and validation with the texts of Django REST framework |
| `accounts` | registration, tokens, passwords, API keys |
| `units` | CVs with their lists, photos, PDFs, visits, analytics |
| `team` | teammates (read only) |
| `web` | public CV pages, the website's files, API documentation, `pwb-tracker.js` |
| `admin` | `/admin/`; `models.go` says what there is, the rest is the same for every model |
| `cloud` | Cloudinary uploads and addresses |
| `migrate` | `pwb release`; numbered SQL files |

- **Few round trips.** Statements travel together (`pgx.Batch`), a CV is read with one query, lists
  are written with one statement each (`units/save.go`).
- **The database belongs to both versions.** Django's tables, names and formats stay, defaults are
  not in the database, and nothing deletes rows by itself: delete children first (`units.Delete`).
  Only add to the schema. An index on a big table goes into a file ending in `.concurrent.sql`.
- **Passwords** are Django's PBKDF2 on purpose. Two at a time (`accounts/passwords.go`), so a burst
  of sign-ins can't slow down everybody else. API secrets are remembered by their SHA-256.
- **Rate limits** are in memory: this is one process. With a second replica they would double.
- **Addresses of visitors:** limits use `Caller` (what the proxy says, never what the client says),
  statistics use `VisitorIP`. Behind Cloudflare both read `CF-Connecting-IP`, but only when the call
  really came from Cloudflare's networks.
- **`API_BASE_URL`** decides by host name: the API's host shows no website, and only it has the admin.
- `web/files/*.gz` are what is sent. After changing a file there: `gzip -9nkf <file>`.

## The public CV page

Rendered by the server (`web/cv.go`, `web/cv/*.html`) with its own small CSS and script
(`web/src/cv.ts`, built by `web/scripts/cv.mjs`). Showing it doesn't count as a visit: only the
script does, because only browsers were ever counted. `html/template` escapes everything; addresses
that aren't http, https, ftp, mailto or tel are left out. `no-transform` keeps Cloudflare from
rewriting email addresses.

## The website (`web/`)

- Preact **without** `preact/compat`: `onInput` for text fields (`onChange` fires late), numbers in
  `style` need a unit, SVG attributes are written as in HTML (`tabindex`, `stroke-width`).
- No libraries for routing, requests, forms, state, icons or charts: `src/lib`, `src/router.tsx`,
  `src/components/Icons.tsx`, `src/components/Charts.tsx` (it looks and moves like Recharts did).
  CodeMirror is only loaded on the two JSON pages.
- **Tailwind stays at 3.4.** Some classes in the code have no effect there and would appear with 4.
- `/`, `/login` and `/register` come as finished HTML (`scripts/prerender.mjs`). For somebody who is
  signed in they stay hidden until the script runs.
- Fonts are exactly Google's files; Inter from elsewhere has other letter shapes.
- `build.target` lists the browsers that have always worked. Newer syntax is translated, newer
  functions are not: don't use them.

## Tests (`server/tests`)

Black box over HTTP. `testdata/golden` was recorded from the Django version, so a difference there
means that the API changed. `-record` writes them anew; only do that for a change that is wanted.
`TestCompare` sends random calls to both versions (`PWB_OLD_URL`, `PWB_OLD_DB`).

## Kept on purpose

Unknown CV names answer 200 with "Profile not found."; `total_views` covers N × 24 hours but the
chart N days; files stay in Cloudinary after they are deleted here; the tabs of the editor save the
form; the dashboard counts only the first 20 CVs against the plan's limit.
