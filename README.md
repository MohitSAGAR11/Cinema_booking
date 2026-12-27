# Cinema ticket booking system

A seat booking server in Go with a small web page. It shows how to solve the double
booking problem: when many people want the same seat at the same moment, exactly one
gets it, and everyone else is told right away.

## The Problem

Two users click "Book" on seat A1 at the same instant. Only one should win.

```bash
User A ──► read seat A1 → "free" ──► write booking ──► success
User B ──► read seat A1 → "free" ──► write booking ──► ???
```
Without any protection, both succeed. Now two people show up for the same seat.

## What it does

- Shows the movies and a seat map for each one. The map refreshes every 2 seconds and
  shows free seats, your hold, other people's holds and booked seats.
- Holds a seat for 2 minutes when you click it, with a countdown. Nobody else can take
  it in that time.
- Confirms the hold, which books the seat, or releases it.
- Frees the seat by itself when the 2 minutes are over.
- Lets only the user who holds a seat confirm or release it.

## How double booking is prevented

Each seat is one Redis key, `seat:{movieID}:{seatID}`. A hold creates that key with
`SET NX` and a time limit of 2 minutes. Redis lets exactly one request create it, and
every other request gets "seat is already taken". Confirming removes the time limit.

Confirm and release run as Lua scripts inside Redis, so nothing can change the seat
between the check and the write. A second key, `session:{sessionID}`, leads from a hold
to its seat.

Three stores in `internal/booking` show the way to this solution:

| File | Where it keeps the seats | When it is enough |
| --- | --- | --- |
| `memory_store.go` | a plain map | one request at a time |
| `concurrent_store.go` | a map behind a lock | one server |
| `redis_store.go` | Redis | several servers. The program uses this one |

## Run it

You need Go 1.25.3 or newer and Docker for Redis.

```bash
docker compose up -d redis
go run ./cmd
```

Open http://localhost:8080 in two browser windows and try to take the same seat.

`docker compose up -d` without a name also starts Redis Commander on
http://localhost:8081, where you can look at the keys.

| Variable | Default | Meaning |
| --- | --- | --- |
| `REDIS_ADDR` | `127.0.0.1:6379` | address of Redis. The server stops if it can't reach it at the start |
| `LISTEN_ADDR` | `:8080` | address the server listens on |

## API

| Request | What it does | Answers |
| --- | --- | --- |
| `GET /movies` | lists the movies with their rows and seats per row | `200` |
| `GET /movies/{movieID}/seats` | lists the held and booked seats. A seat that is not listed is free | `200`, `404` unknown movie |
| `POST /movies/{movieID}/seats/{seatID}/hold` | holds a seat for 2 minutes | `201` with `session_id` and `expires_at`, `409` seat taken, `400` no such seat, `404` unknown movie |
| `PUT /sessions/{sessionID}/confirm` | books the held seat | `200`, `403` someone else's hold, `404` unknown or expired hold |
| `DELETE /sessions/{sessionID}` | gives the held seat back | `204`, `403` someone else's hold, `404` unknown or expired hold |

The last three need a JSON body with a `user_id`, otherwise they answer `400`. If Redis
fails, the answer is `500`. Errors look like `{"error": "seat is already taken"}`.

```bash
curl -X POST http://localhost:8080/movies/dune/seats/A1/hold \
  -H "Content-Type: application/json" -d '{"user_id":"anna"}'
```

There are two built-in movies: `inception` with 5 rows of 8 seats and `dune` with 4 rows
of 6.

## Tests

```bash
go test ./...
```

In one test 100,000 goroutines try to hold the same seat in the in-memory store, and
exactly one succeeds. Another does the same with 1,000 goroutines against Redis. The
tests that need Redis are skipped when it is not running at `REDIS_ADDR`.

## Reading the seat map

Every open page asks for the seat map every 2 seconds. Reading it used to `SCAN`
the whole Redis keyspace for the movie's seats and then `GET` each one, so it
slowed down as other screenings filled up. The seat ids of a screen are known in
advance, so one `MGET` now reads them all. If Redis fails, the endpoint answers
`500` and the page keeps the last seat map it drew.

Time and Redis commands for one seat map view:

| Screenings in Redis | SCAN + GET | MGET |
| --- | --- | --- |
| 2 | 29.8 ms, 27 commands | 1.5 ms, 1 command |
| 50 | 180 ms, 175 commands | 1.2 ms, 1 command |
| 500 | 1,299 ms, 1,545 commands | 1.1 ms, 1 command |

Median of 3 runs on synthetic data: screenings alternating between the two
built-in screen sizes, every other seat held. Setup: Go 1.27.0 on Windows 11
(i7-14700HX), Redis 7.4 on the same machine under WSL2. To repeat it:

```bash
REDIS_ADDR=127.0.0.1:6379 go test -run '^$' -bench SeatMap ./internal/booking
```

## Limits

- There is no login. The page makes up a user id on every visit, and the server trusts
  the `user_id` it gets.
- Movies and screen sizes are fixed in `internal/booking/handler.go`.
- There is no payment step, and a booked seat can't be cancelled.
- The page holds one seat at a time.
- Bookings are kept only in Redis. The compose file gives it no named volume, so
  removing the container removes them.
- The page works on `localhost` or over HTTPS only, because it needs
  `crypto.randomUUID`.
