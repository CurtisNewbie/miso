# 01: Producer path — client, envelope, enqueue helpers

**What to build:** A service can import the asyncq middleware, enable it, and enqueue a task to Redis
through miso helpers without starting a worker. Every payload is a miso envelope carrying the trace
keys. Producer-only services start no server.

**Blocked by:** None (can start immediately).

**Status:** done

- [x] `github.com/hibiken/asynq` v0.24.1 is a direct dependency; `go-redis` stays at v9.0.3 after `go mod tidy`.
- [x] `asyncq.enabled` prop exists, defaults to false, and carries the misoconfig section/prop/doc tags.
- [x] Client bootstrap runs at L2 only when enabled, pings Redis, fails bootstrap when `redis.enabled` is false; the client pool is released with the process (no shutdown close hook, matching `middleware/redis`).
- [x] `Enqueue` wraps the payload and non-empty `flow.GetPropagationKeys()` values into the JSON envelope and enqueues with the caller's context.
- [x] `EnqueueJson` marshals through `util/json` before wrapping.
- [x] There is no raw enqueue path: every payload is an envelope.
- [x] Enqueue with asyncq disabled returns an error instead of panicking.
- [x] Unit tests cover envelope round-trip, non-envelope payload rejection, malformed envelope rejection, and empty trace omission.
- [x] A producer-only bootstrap (no handlers) creates a client and no server.