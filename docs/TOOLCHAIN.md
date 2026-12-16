# SPJ_GROUP_DUET · Supported toolchain (F05)

One toolchain for the developer PC, CI and the server images. Versions come from the repository; the
[technical baseline](TECHNICAL_BASELINE.md) lists the rest of the stack.

## Versions

| Tool | Developer PC | CI (`.github/workflows`) | Server images |
|---|---|---|---|
| Go | 1.27.4 from `backend/go.mod` (an older Go downloads it by itself, `GOTOOLCHAIN=auto`) | `go-version-file: backend/go.mod` | `golang:1.27-alpine` |
| Node and npm | Node 22 with its npm | Node 22 | `node:22-alpine` |
| PostgreSQL | 17, own cluster on port 5433 (`scripts/dev-db.ps1`) | `postgres:17` service on 5432 | `postgres:17-alpine`; API image has `postgresql17-client` |

## Fresh setup, in this order

```powershell
cd backend
go mod download; go mod verify; go mod tidy -diff
go vet ./...
go build -o bin\api.exe .\cmd\api
go test ./...                     # database tests run when TEST_DATABASE_URL is set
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

On Rajan's PC the API uses `:8081` with `API_URL=http://localhost:8081`, because another program holds 8080.

## Start-up checks in the API

- **Busy port.** The API takes its port before any database work. If another program holds it, the API stops with a
  message naming `HTTP_ADDR` and `API_URL`, and the other program keeps running.
- **Database preflight.** Before migrations, the API connects once. A missing server, a missing database and a
  refused sign-in each get their own message, naming the database, user, host and port and saying how to fix it. The
  password is never printed.
- **Start and stop.** Ctrl+C or a stop signal shuts the API down within 15 seconds and frees the port. Migrations and
  backfills are safe to run again, so it can be started again straight away.

## Proof (B01, 2026-12-16)

Run in a disposable Linux container, not on Rajan's PC; PostgreSQL there was 16 in a throwaway cluster (CI runs 17).
`scripts/dev-db.ps1` is a Windows PowerShell script and was not run here.

| Check | Result |
|---|---|
| Fresh clone at `db1cb1f`, empty Go caches: download, verify, tidy, vet, build, test | Go 1.27.4 downloaded by `GOTOOLCHAIN=auto`; all modules verified; tidy clean; 19 packages ok, 0 failed |
| Same clone, empty npm cache: `npm ci`, lint, test, build (Node 22.23.5) | lock unchanged; lint ok; 399 of 399 tests passed; build ok |
| `tsc --noEmit` on that fresh clone | failed before route types existed; fixed by `npm run typecheck` (`next typegen && tsc --noEmit`), which then passed from a clean `.next` |
| `go mod tidy -diff` before the fix | `fpdf` and `qr` were marked indirect though used directly; fixed with `go mod tidy` |
| API with no database server | stopped with "cannot reach PostgreSQL for database … Start it … or fix DATABASE_URL", exit 1, password not shown |
| API with a missing database | stopped with "PostgreSQL is running but database … does not exist", exit 1 |
| API on a port another program held | stopped with the busy-port message, exit 1; the other program still answered HTTP 200 |
| Start, stop, start, stop on an empty database | both runs answered health `ok`, logged "shutting down" and exited 0; the port was free afterwards |
