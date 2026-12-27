# Cinema ticket booking system

Starter code for the gradual explanation on how to create a ticket booking system
to solve for the double booking system and provide a good UX for clients when booking
a ticket and avoid conflicts in a high contention enviroment.

## The Problem

Two users click "Book" on seat A1 at the same instant. Only one should win.

```bash
User A ──► read seat A1 → "free" ──► write booking ──► success
User B ──► read seat A1 → "free" ──► write booking ──► ???
```
Without any protection, both succeed. Now two people show up for the same seat.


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
