# Personal Website Builder

Fill in a CV and get a public page at `/cv/<name>` in one of three templates, a REST API with
tokens or an API key, and statistics about the visitors.

One Go program serves everything: the API, the public CV pages, the website and the admin. The data
is in PostgreSQL, pictures and PDFs are in Cloudinary.

| Folder | What |
|---|---|
| `server/` | the program (Go, standard library and `pgx`) |
| `web/` | the website (Preact, Tailwind 3); its build goes into the program |
| `docker/Dockerfile` | the production image, about 23 MB |
| `backend/`, `frontend/`, the rest of `docker/` | the first version (Django, React). It still runs on the same database and is the way back; see CLAUDE.md |

## Run it

Needs Go 1.26, Node 24 and a PostgreSQL database. Settings are in `.env.example`.

```sh
cp .env.example .env                                      # and fill it in
(cd web && npm ci && npm run build)                       # the website, once
rsync -a --exclude .gitkeep web/dist/ server/internal/web/dist/
set -a; . ./.env; set +a
cd server
go run . release                                          # makes or updates the tables
go run . serve                                            # http://localhost:8000
```

Working on the website: `cd web && npm run dev` serves it at http://localhost:5173 and passes `/api`
on to the program. (The public CV pages are not part of it: the program renders them.)

Everything as in production: `docker build -f docker/Dockerfile -t pwb .`

The first administrator: `POST /api/v1/admin/register/` with `secret_code`. The admin is at `/admin/`.

## Test it

```sh
docker run -d --name pwb-test-db -p 127.0.0.1:55432:5432 -e POSTGRES_USER=pwb -e POSTGRES_PASSWORD=pwb postgres:16
server/test.sh            # everything, about 10 seconds; RACE=1 with the race detector
cd web && npm run check   # types
```

The tests need a built website in `server/internal/web/dist` (see above).
