# Room booking API

REST API for booking meeting rooms, with a small Thai web UI. Go + Fiber + GORM, runs on PostgreSQL or
MySQL/MariaDB.

## Web UI

Open `/` (for example `https://room-booking-no-agent.onrender.com/`). The page lists rooms, creates rooms,
shows a room's bookings for a chosen day in the browser's time zone, books a slot and cancels bookings.
It is plain HTML/CSS/JS embedded in the binary (`internal/adapter/web/static`), served from the same origin
as the API, with a strict Content-Security-Policy (no inline code) and user text rendered only as text.

## Run

```bash
DB_DRIVER=postgres \
DB_DSN="host=localhost user=booking password=*** dbname=booking port=5432 sslmode=disable TimeZone=UTC" \
DB_AUTO_MIGRATE=true go run ./cmd/api
```

MySQL: `DB_DRIVER=mysql DB_DSN="booking:***@tcp(localhost:3306)/booking?parseTime=true&loc=UTC&charset=utf8mb4"`.

All configuration comes from environment variables. Invalid values are all reported at start-up.

| Env | Default | |
|---|---|---|
| `PORT` | `8080` | listen port, used when `HTTP_ADDR` is unset (Render sets it) |
| `HTTP_ADDR` | `:$PORT` | full listen address, overrides `PORT` |
| `HTTP_READ_TIMEOUT` | `5s` | |
| `HTTP_WRITE_TIMEOUT` | `10s` | |
| `HTTP_IDLE_TIMEOUT` | `60s` | |
| `HTTP_BODY_LIMIT_BYTES` | `65536` | |
| `REQUEST_TIMEOUT` | `5s` | deadline for each request, DB work included; must be < `HTTP_WRITE_TIMEOUT` |
| `SHUTDOWN_TIMEOUT` | `10s` | graceful shutdown after SIGTERM |
| `HEALTH_TIMEOUT` | `2s` | DB ping timeout of `/healthz` |
| `DB_DRIVER` | `postgres` | `postgres` or `mysql` |
| `DB_DSN` | `$DATABASE_URL` | required: DSN or URL (`postgres://user:pass@host:5432/db`) |
| `DATABASE_URL` | | used when `DB_DSN` is unset |
| `DB_MAX_OPEN_CONNS` | `25` | |
| `DB_MAX_IDLE_CONNS` | `25` | |
| `DB_CONN_MAX_LIFETIME` | `30m` | |
| `DB_AUTO_MIGRATE` | `false` | create/update tables on start |
| `DEFAULT_TIMEZONE` | `Asia/Bangkok` | how `?date=` is read when `?tz=` is not sent |
| `BOOKING_MAX_ADVANCE_DAYS` | `90` | how far ahead a booking may start |

`GET /healthz` pings the database: `200 {"status":"ok","database":"ok"}`, or `503` problem+json when the
database does not answer within `HEALTH_TIMEOUT`.

## Docker

```bash
docker build -t room-booking .
docker run --rm -p 8080:8080 -e DATABASE_URL="postgres://booking:***@host.docker.internal:5432/booking" -e DB_AUTO_MIGRATE=true room-booking
```

The image is a static binary on `distroless/static` running as a non-root user.

## Deploy on Render

**Blueprint (one click):** Render → **New → Blueprint** → pick this repository, branch `master`, leave
Blueprint Path empty. [`render.yaml`](render.yaml) creates the `room-booking-db` PostgreSQL database and
the `room-booking-no-agent` Docker web service (free plans, region singapore), wires `DATABASE_URL`,
turns on `DB_AUTO_MIGRATE` and sets the health check to `/healthz`. Then check
`https://<service>.onrender.com/healthz`.

**Manual:**

1. Push this repository to GitHub or GitLab.
2. In Render: **New → Postgres**. Pick a region and create it. Copy its **Internal Database URL**.
3. **New → Web Service**, connect the repository. Render detects the `Dockerfile`; keep runtime **Docker**.
   Use the same region as the database.
4. Environment variables:
   - `DATABASE_URL` = the Internal Database URL from step 2
   - `DB_DRIVER` = `postgres`
   - `DB_AUTO_MIGRATE` = `true` (creates the tables on start; safe to keep on)
   - optional: `DEFAULT_TIMEZONE`, `BOOKING_MAX_ADVANCE_DAYS`, `REQUEST_TIMEOUT`, ...
   - do not set `PORT` or `HTTP_ADDR`: Render injects `PORT` and the app listens on it.
5. **Advanced → Health Check Path** = `/healthz`. Render only switches traffic to a new deploy once it
   returns 200, so a deploy that cannot reach the database does not replace the running one.
6. Create the service, wait for the deploy, then check `https://<service>.onrender.com/healthz`.

Notes: the Internal URL only works from Render services in the same region; to connect from outside
Render use the External URL with `?sslmode=require`. On deploys Render sends SIGTERM; the app drains
requests within `SHUTDOWN_TIMEOUT` (10s by default).

## Also on Netlify (proxy to Render)

Netlify cannot run Docker or a long-running Go server, so `room-booking-no-agent.netlify.app` is a
reverse proxy: every path (`/api/v1/*`, `/healthz`) is forwarded to the Render service. The API, the
database and all booking rules stay on Render.

1. Deploy on Render first (section above) and note the service URL, e.g.
   `https://room-booking-no-agent.onrender.com`.
2. Netlify: **Add new site → Import an existing project → GitHub** → pick `room-booking-no-agent`.
   Set the site name to `room-booking-no-agent`. Build settings come from `netlify.toml`
   (`sh scripts/netlify-build.sh`, publish `netlify-dist`); leave them as they are.
3. Add environment variable `RENDER_URL` = the Render URL from step 1, then deploy.
   The build fails on purpose if `RENDER_URL` is missing or not `https://`.
4. Check `https://room-booking-no-agent.netlify.app/healthz`.

If the Render URL changes, update `RENDER_URL` on Netlify and redeploy.

## API (`/api/v1`)

| Method | Path | Success | Errors |
|---|---|---|---|
| POST | `/rooms` `{name, capacity}` | 201 + `Location` | 400, 409 name taken, 415, 422 |
| GET | `/rooms?limit=20&after=<cursor>` | 200 `{data, next_cursor}` | 422 |
| GET | `/rooms/{id}` | 200 | 400, 404 |
| POST | `/rooms/{id}/bookings` `{booked_by, title?, start_at, end_at}` | 201 + `Location` | 400, 404 room, 409 overlap, 415, 422, 503 busy |
| GET | `/rooms/{id}/bookings?date=YYYY-MM-DD&tz=Asia/Bangkok` | 200 `{data}` | 400, 404, 422 |
| GET | `/bookings/{id}` | 200 | 400, 404 |
| DELETE | `/bookings/{id}` (cancel) | 204 | 400, 404, 409 already cancelled / ended |

Errors are RFC 9457 `application/problem+json`. Any endpoint may answer 503 with `Retry-After: 1`
when the request hits `REQUEST_TIMEOUT` (typically: many people booking the same room at once). Times are RFC 3339 (`2026-12-03T10:00:00+07:00`) and returned in UTC.

## Booking rules

- Length at least 15 minutes and at most 4 hours (any minute, no 15-minute grid); start must not be in
  the past and at most `BOOKING_MAX_ADVANCE_DAYS` ahead.
- Intervals are half-open `[start, end)`: 10:00–11:00 and 11:00–12:00 do not overlap.
- No overlapping active bookings in the same room, even under concurrent requests: the insert runs in a
  READ COMMITTED transaction that first takes `SELECT ... FOR UPDATE` on the room row, then checks overlap,
  then inserts. Works the same on PostgreSQL and MySQL/InnoDB (both covered by the integration tests).
  A request waiting for that lock gives up at its `REQUEST_TIMEOUT` deadline, so a hot room cannot
  exhaust the connection pool.
- Cancel is a soft cancel (`status = cancelled`); cancelled bookings free the slot and are hidden from the day list.
- The day list returns active bookings that overlap the day, including ones crossing midnight.

## Test

```bash
make test               # unit tests with -race
make test-integration   # TEST_PG_DSN / TEST_MYSQL_DSN must point at throwaway databases
make lint               # gofmt, go vet, golangci-lint
```
