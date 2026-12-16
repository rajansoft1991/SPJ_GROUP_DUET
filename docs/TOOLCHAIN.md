# SPJ_GROUP_DUET · Supported toolchain (F05)

One toolchain for the developer PC, CI and the server images. Versions come from the repository; the
[technical baseline](TECHNICAL_BASELINE.md) lists the rest of the stack.

## Versions

| Tool | Developer PC | CI (`.github/workflows`) | Server images |
|---|---|---|---|
| Go | 1.27.4 from `backend/go.mod` (an older Go downloads it by itself, `GOTOOLCHAIN=auto`) | `go-version-file: backend/go.mod` | `golang:1.27-alpine` |
| Node and npm | Node 22.24.0 with its npm (`frontend/.nvmrc`); any 22 from 22.22.2 runs | `node-version-file: frontend/.nvmrc` | `node:22.24.0-alpine` |
| PostgreSQL | 17, own cluster on port 5433 (`scripts/dev-db.ps1`) | PostgreSQL 17 from `apt.postgresql.org` (signing key fingerprint checked), run on the runner on 5432; no Docker Hub image | `postgres:17-alpine`; API image has `postgresql17-client` |

### Why Node 22.24.0

The lock file needs Node 22.22.2 or later on the 22 line: `jsdom` and `w3c-xmlserializer` ask for
`^22.22.2 || ^24.15.0 || >=26.0.0` and `undici` for `>=22.19.0`. On Node 22.14.0, for example, a clean Windows
install ran but `context-selector.test.tsx` stopped in jsdom before any test ran (owner's check, round 1). 22.24.0 is the newest Node 22 release (2026-12-07) and the one tested below; the
only lock entry it does not meet is the optional `@img/sharp-win32-ia32`, which npm installs only on 32-bit Windows.

`frontend/package.json` says `"engines": {"node": "^22.22.2"}` and `frontend/.npmrc` sets `engine-strict=true`, so
`npm ci` and `npm install` stop before installing anything on another Node. Every npm script (`dev`, `build`, `start`,
`lint`, `typecheck`, `test`) first runs `scripts/check-node.mjs`, which stops with this message:

```text
Node 22.14.0 is not supported for the SPJ_GROUP_DUET web app.
Use Node 22.24.0 (the tested release; any Node 22 from 22.22.2 also works).
Install it from https://nodejs.org/en/download or with a version manager, then run the command again.
See docs/TOOLCHAIN.md.
```

To move to a newer Node, change `frontend/.nvmrc`, the `FROM` lines in `frontend/Dockerfile` and this page together,
and run the fresh setup below on it first.

## Fresh setup, in this order

```powershell
cd backend
go mod download; go mod verify; go mod tidy -diff
go vet ./...
go build -o bin\api.exe .\cmd\api
go test ./...                     # database tests run only when TEST_DATABASE_URL is set; then add -p 1,
                                  # because they share that one database and migrate it
cd ..\frontend
npm ci                            # installs exactly package-lock.json; fails if it disagrees with package.json
npm run typecheck                 # next typegen, then tsc
npm run lint
npm test
npm run build
```

`go mod verify` checks every module against `go.sum`; `go mod tidy -diff` shows nothing when `go.mod` and `go.sum` are
complete. `npm ci` never rewrites the lock file. Development-only packages (`devDependencies`, Go test modules) are
not part of the server images' runtime.

## Hostnames and ports

| Part | Default | Must agree with |
|---|---|---|
| Database (PC) | `localhost:5433`, database `spj_group_duet` | `DATABASE_URL` in `backend\.env`, written by `dev-db.ps1 init` |
| API | `HTTP_ADDR=:8080` | `API_URL` for the web app (default `http://localhost:8080`, set in `frontend\.env.local` when changed) |
| Web app | `http://localhost:3000` (Next takes the next free port if busy) | `APP_BASE_URL` in `backend\.env`, used in email links |
| Server | Caddy on 80 and 443; API 8080 and web 3000 inside Docker | `DOMAIN` in `deploy/.env` |

Ports on a PC differ, so no PC port is fixed here. `:8081` is only an example of a free port when another program holds
8080. Read the two settings and make them agree before starting the API and the web app:

```powershell
Select-String -Path backend\.env -Pattern '^HTTP_ADDR='        # the API's port, for example HTTP_ADDR=:8081
Select-String -Path frontend\.env.local -Pattern '^API_URL='   # must use the same port, for example API_URL=http://localhost:8081
```

No line means the default: `HTTP_ADDR=:8080` and `API_URL=http://localhost:8080`.

## Start-up checks in the API

- **Busy port.** The API takes its port before any database work. If another program holds it, the API stops with a
  message naming `HTTP_ADDR` and `API_URL`, and the other program keeps running.
- **Database preflight.** Before migrations, the API connects once. A missing server, a missing database and a
  refused sign-in each get their own message, naming the database, user, host and port and saying how to fix it. The
  password is never printed.
- **Start and stop.** Ctrl+C or a stop signal shuts the API down within 15 seconds and frees the port. Migrations and
  backfills are safe to run again, so it can be started again straight away.

## Proof (B01, 2026-12-16)

The first table is the original B01 run, kept as history. Correction round 1 is in the second table.

Run in a disposable Linux container, not on Rajan's PC; PostgreSQL there was 16 in a throwaway cluster (CI runs 17).
`scripts/dev-db.ps1` is a Windows PowerShell script and was not run here.

| Check | Result |
|---|---|
| Fresh clone at `db1cb1f`, empty Go caches: download, verify, tidy, vet, build, test | Go 1.27.4 downloaded by `GOTOOLCHAIN=auto`; all modules verified; tidy clean; 19 packages ok, 0 failed |
| Same clone, empty npm cache: `npm ci`, lint, test, build (Node 22.23.5, the container's Node; the supported release then said only "22") | lock unchanged; lint ok; 399 of 399 tests passed; build ok |
| `tsc --noEmit` on that fresh clone | failed before route types existed; fixed by `npm run typecheck` (`next typegen && tsc --noEmit`), which then passed from a clean `.next` |
| `go mod tidy -diff` before the fix | `fpdf` and `qr` were marked indirect though used directly; fixed with `go mod tidy` |
| API with no database server | stopped with "cannot reach PostgreSQL for database … Start it … or fix DATABASE_URL", exit 1, password not shown |
| API with a missing database | stopped with "PostgreSQL is running but database … does not exist", exit 1 |
| API on a port another program held | stopped with the busy-port message, exit 1; the other program still answered HTTP 200 |
| Start, stop, start, stop on an empty database | both runs answered health `ok`, logged "shutting down" and exited 0; the port was free afterwards |

### Correction round 1 (Node release and version check)

Run in the same kind of disposable Linux container with official Node builds unpacked under a work folder and put on
`PATH` only for these commands; the container's own Node and Rajan's PC were not changed.

| Check | Result |
|---|---|
| Node 22.14.0, fresh copy, empty npm cache: `npm ci` | stopped with `EBADENGINE` "Required: {\"node\":\"^22.22.2\"}"; nothing installed |
| Node 22.14.0: `npm run lint`, `npm test` | each stopped at once with the message above, exit 1 |
| Node 22.24.0 (npm 10.9.9), fresh copy, empty npm cache: `npm ci` | 527 packages including development packages; lock file unchanged (same SHA-256 before and after) |
| Node 22.24.0: `npm run typecheck`, `npm run lint`, `npm test`, `npm run build` | all passed; 399 of 399 tests in 12 files, `context-selector.test.tsx` 22 of 22 |
| Go, whole backend after round 1, throwaway database, `go test -p 1 ./...` | 20 packages ok, 0 failed; only `TestDemoUnitsCoverItems` skipped (it needs the demo database, which CI provides). Without `-p 1` two packages migrated the shared database at once and one failed, so the setup line now says `-p 1` |
| CI database after Docker Hub refused `postgres:17` (429 on five attempts of run 49895626645) | the Backend job now installs PostgreSQL 17 from the PostgreSQL project's apt repository after checking its signing key fingerprint, and starts it on the runner with the same user, password, port and database as before; every test step is unchanged. Production images unchanged |
| `frontend/Dockerfile` on `node:22.24.0-alpine` | not built here: the container has the Docker client but no Docker engine; CI does not build images |
