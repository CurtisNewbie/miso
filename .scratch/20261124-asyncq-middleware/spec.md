# Asyncq Redis task queue middleware

Status: done

## Problem Statement

miso has Kafka and RabbitMQ middleware for streams and events, and `middleware/task` for cron and
master-worker scheduling. It has no Redis-backed work queue: a unit of work a request must run
later, with retries, delay, uniqueness, and queue priority. Services wire asynq by hand today, each
repeating redis config, connection ownership, trace propagation, panic handling, and graceful
shutdown. Trace context stops at the enqueue call.

## Solution

Add `middleware/asyncq`, a thin miso-style adapter over `github.com/hibiken/asynq` v0.24.1. Importing
the package registers bootstrap callbacks that build the asynq client (and server, when handlers
exist) from the existing `redis.*` properties, in miso's ordered lifecycle. Applications register
Rail-first handlers and enqueue through helpers that wrap every payload in the miso trace envelope;
asynq's options and task info stay asynq's own types. asynq's retry, scheduling, uniqueness, queue
priority and archival semantics are used unchanged.

## User Stories

1. As a service author, I want to import one middleware package and get a working asynq client, so that I do not wire Redis connections in every service.
2. As a service author, I want to register a handler before bootstrap and have the server start only when I have handlers, so that producer-only services do not run idle workers.
3. As a service author, I want my handler to receive a `flow.Rail`, so that logs and downstream calls keep the request's trace.
4. As a service author, I want the task payload in my handler exactly as I sent it, so that I do not decode transport envelopes.
5. As a service author, I want task type, id, queue, retry count and max retry in my handler, so that I can log and branch without reaching into asynq internals.
6. As a service author, I want a JSON handler helper, so that typed payloads do not need boilerplate unmarshalling.
7. As a service author, I want JSON enqueue helpers, so that enqueueing a struct is one call, matching `kafka.WriteMessageJson`.
8. As a service author, I want to pass asynq options such as delay, max retry, task id, uniqueness and queue at enqueue time, so that all asynq scheduling features stay available.
9. As a service author, I want a panic in my handler logged with a stack and retried, so that one bad task does not kill the worker.
10. As a service author, I want handler errors returned to asynq unchanged, so that asynq's retry and archive semantics work as documented.
11. As an operator, I want to set concurrency, queue names and priorities, strict priority and shutdown timeout from `conf.yml`, so that tuning needs no rebuild.
12. As an operator, I want a code hook to override the asynq server config, so that retry policy, error handling, aggregation and logging are still reachable.
13. As an operator, I want malformed queue config to fail bootstrap with a clear error, so that a typo does not silently drop a queue.
14. As an operator, I want enabling asyncq without redis to fail fast, so that a missing dependency is loud.
15. As an operator, I want the server to drain in-flight tasks on shutdown, so that deploys do not lose work.
16. As an operator, I want trace keys propagated from producer to worker, so that one trace covers the enqueue and the processing.
17. As a maintainer, I want the envelope, prop parsing and dispatch testable without Redis, so that the default suite stays green on a laptop.
18. As a maintainer, I want one env-gated end-to-end test over a live Redis, so that enqueue-to-handler behaviour is verified as a whole.
19. As a maintainer, I want the version trade-off written down, so that the next reader knows why v0.24.1 is pinned.
20. As a reader, I want a miso reference page and generated config table entry, so that usage is documented with the other middleware.

## Implementation Decisions

- New middleware package `asyncq` under `middleware/`, package name `asyncq`. It depends on `github.com/hibiken/asynq` v0.24.1. No go-redis version change: v0.24.1 requires exactly `github.com/redis/go-redis/v9` v9.0.3, matching the repo pin.
- v0.24.1 is chosen over v0.26.0 deliberately. v0.26.0 adds task headers and client injection, but needs go-redis >= v9.14.1 repo-wide. The trade-off is recorded in an ADR.
- asyncq builds its own asynq Redis client from the existing `redis.*` properties; it does not share `middleware/redis`'s client and does not import that package. `redis.enabled` is still a precondition.
- Two bootstrap callbacks, both conditioned on `asyncq.enabled`:
  - Client at `BootstrapOrderL2`, before the web server. Pings Redis and fails bootstrap on error.
  - Server in a `miso.OnAppReady` callback, so the worker starts only after every component is bootstrapped and `PostServerBootstrap` has finished, and only when at least one miso handler is registered (`handlerCount > 0`, mirroring `middleware/task`'s `dtasks.Size() > 0`). Builds the config (a malformed `asyncq.queues` fails here), pings Redis, then `Start`s the asynq server.
- `asyncq.enabled=true` with `redis.enabled=false` returns a bootstrap error; asyncq does not force-enable redis.
- The asynq `ServeMux` is package-private and created eagerly. `RegisterHandler` and `RegisterHandlerJson` must be called before bootstrap; the package does not guard late registration beyond documenting it.
- Handlers are wrapped individually: restore trace from the envelope, build the `Rail`, collect task metadata, recover panics with a stack, log the failure with the Rail, and return the error to asynq. Every task payload must be an envelope; a payload that is not one fails the task, wrapped in `asynq.SkipRetry` so it is archived instead of retried.
- Trace envelope: every payload enqueued through miso is a JSON object carrying the propagation key map and the base64-encoded original payload. There is no prefix. A payload that is not this body is an error.
- Only propagation keys known to `flow.GetPropagationKeys()` are written and restored; unknown keys in an envelope are ignored. Empty values are not written.
- `Enqueue` takes typename, payload and asynq options instead of an `*asynq.Task`, because asynq does not expose a task's own options, so rebuilding a task from `asynq.NewTask` would silently drop them.
- Enqueue uses `EnqueueContext(rail, ...)` so the enqueue operation observes the caller's context and keeps the trace visible.
- JSON helpers use the repo's `util/json`, matching Kafka.
- The asynq server gets a miso `Logger` adapter so asynq's own messages reach miso logs, and a custom `ErrorHandler` that restores the task envelope's trace values and logs with the task metadata, so failure logs share the handler's trace id; an invalid envelope logs on a new Rail. The handler wrapper logs panics; the error handler logs returned errors. asynq's default retry delay, max retry (25) and task timeout (30m) are untouched unless set per task or in the server config hook.
- Shutdown: server shutdown hook at `DefShutdownOrder-2`, synchronous, so it blocks until in-flight tasks drain (capped by `asyncq.shutdown-timeout`). There is no client close hook: miso starts every shutdown hook before awaiting them, so a close at any order races the HTTP drain at `DefShutdownOrder`. The client's pool is released with the process, matching `middleware/redis`, which never closes its client.
- No Inspector, health indicator, Prometheus metrics, or Scheduler management in v1. The asynq Scheduler remains available to applications directly; cron in miso stays `middleware/task`.
- Documentation: new `skills/miso/references/asyncq.md`, a row in `skills/miso/SKILL.md`, an entry in the repo `AGENTS.md` reference list, a glossary entry for **Queued task**, regeneration of `doc/config.md` from the prop tags, and `doc/adr/0002-asynq-v0.24.1-pin.md`.

## Contracts

### Data

Trace envelope, written by every miso enqueue helper:

| Element | Shape | Rule |
|---|---|---|
| Trace map | JSON object `string -> string` at key `trace` | Keys are `flow.GetPropagationKeys()`; empty values omitted; unknown keys ignored on read. |
| Payload | base64 standard string at key `payload` | Base64 of the exact bytes the caller passed or the JSON helpers produced. |
| Body | JSON object with a present base64 string `payload`; `trace` optional | Any other payload is an error. |

`Task` passed to miso handlers:

| Field | Type | Source |
|---|---|---|
| `Type` | `string` | asynq task type |
| `Payload` | `[]byte` | payload unwrapped from the envelope |
| `ID` | `string` | `asynq.GetTaskID(ctx)`; empty when absent |
| `Queue` | `string` | `asynq.GetQueueName(ctx)`; empty when absent |
| `RetryCount` | `int` | `asynq.GetRetryCount(ctx)`; zero when absent |
| `MaxRetry` | `int` | `asynq.GetMaxRetry(ctx)`; zero when absent |
| `Raw()` | `*asynq.Task` | original task, for `ResultWriter()` and other asynq access |

### Interfaces

| API | Contract | Failure |
|---|---|---|
| `RegisterHandler(typePattern string, h func(rail flow.Rail, t Task) error)` | Registers a handler on the package's mux; a type matches exactly or by the longest pattern prefix. | Panics on a duplicate pattern, as asynq's `ServeMux.Handle` does. |
| `RegisterHandlerJson[T any](typePattern string, h func(rail flow.Rail, t Task, payload T) error)` | Unmarshals `Task.Payload` into `T` before calling `h`; same matching as `RegisterHandler`. | Unmarshal error is logged and returned to asynq as a task failure. |
| `Enqueue(rail flow.Rail, typename string, payload []byte, opts ...asynq.Option) (*asynq.TaskInfo, error)` | Wraps payload and trace, enqueues with the caller's context. | Error when the client is not initialized, envelope construction fails, or asynq enqueue fails. |
| `EnqueueJson(rail flow.Rail, typename string, v any, opts ...asynq.Option) (*asynq.TaskInfo, error)` | Marshals `v`, then behaves as `Enqueue`. | Marshal error, plus the `Enqueue` failures. |
| `SetServerConfig(fn func(*asynq.Config))` | Hook applied after props, before `NewServer`; nil is ignored. Calls after bootstrap have no effect. | None. |

### Config

All keys owned by `middleware/asyncq`:

| Key | Type | Default | Effect |
|---|---|---|---|
| `asyncq.enabled` | bool | `false` | Registers and runs asyncq bootstrap. |
| `asyncq.concurrency` | int | `0` | Passed to `asynq.Config.Concurrency`; `0` means asynq's `NumCPU` default. |
| `asyncq.queues` | string | `default:1` | Comma-separated `name:priority`; parsed into `asynq.Config.Queues`. Every priority must be a positive integer; duplicate names and malformed entries fail bootstrap. |
| `asyncq.strict-priority` | bool | `false` | `asynq.Config.StrictPriority`. |
| `asyncq.shutdown-timeout` | duration | `8s` | `asynq.Config.ShutdownTimeout`; caps in-flight drain during shutdown. |

Read-only inputs from `middleware/redis`. asyncq does not import that package, so it mirrors
`redis.address`, `redis.port` and `redis.database` with the same defaults; `redis.enabled` has no
default on purpose.

| Key | Use |
|---|---|
| `redis.address`, `redis.port` | Joined into the asynq Redis address; defaults `localhost` and `6379`, mirrored in `middleware/asyncq`. |
| `redis.username`, `redis.password` | Credentials for the asynq client; no defaults, matching `middleware/redis`. |
| `redis.database` | Database index for asynq keys; default `0`, mirrored in `middleware/asyncq`. |
| `redis.enabled` | Must be `true` when `asyncq.enabled` is `true`; no default, so enabling asyncq makes the operator enable Redis explicitly. |

## Invariants

- asyncq never mutates the caller's payload bytes; the envelope is built from a copy.
- A handler always receives the payload unwrapped from the envelope and a `Rail`; a payload without a valid envelope fails the task before the handler runs.
- Trace restoration is restricted to `flow.GetPropagationKeys()`; an envelope cannot inject arbitrary context keys.
- Every enqueue goes through the miso helpers and is envelope-wrapped; there is no raw enqueue path, and handlers accept only envelopes.
- The server never starts without at least one registered miso handler.
- The server drains on shutdown before the process exits; the client is never closed by a shutdown hook, so in-flight HTTP handlers can keep enqueuing until the process exits. The package starts no goroutine that outlives the process.
- Handler errors are returned to asynq unchanged; only panics are converted, and they become errors.
- asyncq owns its Redis client; `middleware/redis` and `middleware/task` are unaffected.
- Bootstrap errors are returned, never panics; fatal conditions follow miso's existing bootstrap error behaviour.
- `Task` metadata is read at dispatch time, not at enqueue time.

## States and failure

Lifecycle states:

| State | Entered when | Behaviour |
|---|---|---|
| Disabled | `asyncq.enabled=false` | No client, no server; `Enqueue` returns an error. |
| Producer-only | enabled, no handlers | Client bootstrapped and pinged; no server, no pollers. |
| Consumer | enabled, one or more handlers | Client at L2; the server starts on `OnAppReady` and serves the registered patterns. |
| Shutting down | shutdown hooks run | Server stops accepting and drains in-flight tasks up to `asyncq.shutdown-timeout`; no client close hook runs. |
| Stopped | hooks complete | The client stays open for handlers still finishing their requests and is released with the process exit. |

Failure handling:

- Missing `redis.enabled`: bootstrap error naming the precondition.
- Malformed `asyncq.queues`: bootstrap error naming the offending entry.
- Redis unreachable at bootstrap: the L2 client ping fails bootstrap. A failure while starting the server on `OnAppReady` is logged by miso and does not stop the process, matching how other `OnAppReady` users behave.
- Handler returns an error: returned to asynq unchanged; asynq retries according to the task's max retry and delay, then archives.
- Handler panics: recovered, logged with stack and Rail, returned as an error, so asynq retries.
- Handler returns `asynq.SkipRetry`: passed through unchanged, so asynq archives instead of retrying.
- Enqueue after Redis becomes unreachable, or after a caller closed the client: asynq's error is returned as-is.
- Malformed envelope: logged with the task id and queue, then returned wrapped in `asynq.SkipRetry`, so asynq archives it instead of retrying; never silently treated as raw.
- Partial success does not exist: one enqueue is one asynq enqueue; one task is one handler call.

## Boundaries

- Redis: asyncq is the only writer and reader of its asynq keys. It uses a dedicated client built from `redis.*`, the same server and database as the rest of miso. Ordering is per asynq queue and worker concurrency, not global. Idempotency is the caller's concern; asynq's `Unique` option provides enqueue-time deduplication only. When Redis is down at bootstrap, startup fails; when it drops at runtime, asynq surfaces the failure through its client and server.
- Queues are miso-only: every task payload is the envelope. A non-miso consumer reading a miso-produced task sees the JSON envelope, and a producer that is not miso must write it. There is no raw enqueue path.
- `middleware/task`: independent. asyncq does not use its scheduler or storage.
- asynq types: `*asynq.TaskInfo`, `asynq.Task` (via `Task.Raw()`) and `asynq.Option` are part of the public surface; `*asynq.Client` and `*asynq.ServeMux` stay internal.

## Testing Decisions

Good tests assert behaviour observable through the package boundary: an enqueued task reaches a handler with its payload, trace keys and metadata; invalid config fails bootstrap; a panic is retried; disabled asyncq refuses enqueue. Tests do not assert private field layout or call unexported helpers except at the envelope seam, where the wire format is the contract.

Agreed seams:

1. **In-package unit seam (no Redis).** Envelope encode/decode round-trip, non-envelope payload rejection, malformed body error, and `asyncq.queues` parsing through the exported/package-level config path. Prior art: `middleware/rabbit/bus_test.go` and the prop-driven tests in `middleware/redis`.
2. **Public bootstrap + live Redis seam (env-gated).** `miso.PrepareTestEnv` with props set programmatically (`redis.enabled`, address, `asyncq.enabled`), a handler registered through `RegisterHandlerJson`, a task enqueued through `EnqueueJson`, and an assertion that the handler runs with the marshalled payload, a non-empty Rail trace id, and the expected task type/queue. Gate: `MISO_ASYNCQ_REDIS_TESTS=1`, mirroring `MISO_RABBIT_BROKER_TESTS`. Prior art: `requireRabbitBroker` in `middleware/rabbit/rabbitmq_test.go`.

The full suite must pass with the gate off. With Redis up, the gated test runs and is reported as run, not skipped. `miso.PrepareTestEnv` consumes the bootstrap callbacks, so the gated test runs once per process: use `-count=1`, and a repeat run in the same process skips with a message instead of failing.

## Required Skills

- `miso` — bootstrap order, prop tags and defaults, Rail usage, middleware package layout, `errs`, logger conventions.
- `tdd` — the two seams above, red then green.
- `code-review` — the repo checklist plus `skills/miso/references/code-review-checklist.md`.

## Out of Scope

- Health indicator, Prometheus metrics, or any monitoring endpoint for queues.
- `asynq.Inspector` management or an admin UI.
- `asynq.Scheduler` / cron management. Cron stays `middleware/task`.
- Task headers and shared-client injection from asynq v0.26.
- Bumping `go-redis` repository-wide.
- Periodic task aggregation, group aggregation and unique-task policy beyond asynq's per-task options.
- Migrating existing `middleware/task` or Kafka/RabbitMQ users.

## Further Notes

- Revisit the v0.24.1 pin when a repository-wide go-redis bump is acceptable. v0.26 then gives task headers (no envelope) and `NewClientFromRedisClient`/`NewServerFromRedisClient` (shared connection pool).
- `doc/config.md` is generated by `misoconfig`; the implementation must run it so the new props appear in the generated table.
- The reference page should state the envelope wire format and the producer-only vs consumer bootstrap split.