# Asyncq

Redis-backed task queue built on asynq. A producer enqueues a unit of work now; a worker runs it later with asynq's retry, delay, uniqueness, queue priority and archival behaviour unchanged.

**Package:** `github.com/curtisnewbie/miso/middleware/asyncq`

`middleware/task` runs cron jobs and master-worker tasks on a schedule. asyncq carries one task from a request to a worker. asynq's options and task info stay asynq's own types.

## Configuration

```yaml
redis:
  enabled: true                  # required by asyncq

asyncq:
  enabled: true
  concurrency: 4                 # 0 lets asynq size the pool from the CPU count
  queues: critical:10,default:1
  strict-priority: false
  shutdown-timeout: 8s
```

Defaults, descriptions and the property constants are in the generated [configuration table](../../../doc/config.md) under Asyncq Configuration.

asyncq reads `redis.enabled`, `address`, `port`, `username`, `password` and `database` without importing `middleware/redis`. It mirrors the connection defaults locally, so a service importing only asyncq still dials `localhost:6379`. `redis.enabled` has no default on purpose: enabling asyncq makes the operator enable Redis explicitly.

`asyncq.queues` is a comma-separated `name:priority` list. A malformed entry, a non-positive priority, a duplicate name or an empty list fails bootstrap and names the offending entry.

**The worker consumes only the queues that `asyncq.queues` lists.** asynq accepts an enqueue to any other queue without error, and that task is then never processed.

## Bootstrap Split

Importing the package registers two bootstrap callbacks. Both check `asyncq.enabled`, and neither runs while it is false.

The client callback runs at `BootstrapOrderL2`, before the web server. It checks that `redis.enabled` is true, pings Redis and builds the client. A failure stops bootstrap.

The worker starts from a `miso.OnAppReady` callback: after every component is bootstrapped and `PostServerBootstrap` has finished, and only when at least one handler is registered. It builds the config, pings Redis and starts the asynq server, so a task never runs against half-initialized state. A failure there is logged by miso and does not stop the process; the L2 client bootstrap stays the fatal check.

`RegisterHandler` and `RegisterHandlerJson` are the only registration paths, and each one counts. A service that registers no handler gets a client but no worker.

A producer-only service therefore never starts a worker. `asyncq.enabled=true` with `redis.enabled=false` returns a bootstrap error that names the precondition, so asyncq never forces Redis on.

Register handlers before the app is ready, because the `OnAppReady` callback starts serving from the mux those calls fill. The package does not guard late registration.

```go
func main() {
    miso.PreServerBootstrap(func(rail miso.Rail) error {
        asyncq.RegisterHandlerJson("order:receipt", handleReceipt)
        return nil
    })
    miso.BootstrapServer(os.Args)
}
```

## Registering Handlers

`RegisterHandler` takes a type pattern and a Rail-first handler. The handler receives the task payload already unwrapped from the trace envelope, together with the metadata asynq knows at dispatch time.

The pattern follows asynq's rules: a type matches exactly, or by the longest registered prefix. `order:` serves `order:receipt`, and registering `order:receipt` as well wins for that type. Use the `domain:action` form so prefix matching is what you expect.

```go
type SendReceipt struct {
    OrderId string `json:"orderId"`
}

asyncq.RegisterHandler("order:receipt", func(rail flow.Rail, t asyncq.Task) error {
    rail.Infof("receipt task %v, retry %v/%v, payload: %s",
        t.ID, t.RetryCount, t.MaxRetry, t.Payload)
    return nil
})
```

`RegisterHandlerJson[T]` unmarshals `Task.Payload` into `T` with the repo's `util/json` before calling the handler. A payload that does not unmarshal is logged with the Rail and returned to asynq as a task failure, so the handler does not run.

```go
asyncq.RegisterHandlerJson("order:receipt:json", func(rail flow.Rail, t asyncq.Task, p SendReceipt) error {
    rail.Infof("sending receipt for order %v", p.OrderId)
    return nil
})
```

The handler's return value goes back to asynq unchanged. That includes `asynq.SkipRetry`, which archives the task instead of retrying it. A panic is recovered, logged with a stack and the task's Rail, then returned as an error so asynq retries.

Registering the same pattern twice panics, the same way `asynq.ServeMux.Handle` does.

## Enqueuing

`Enqueue` takes the task type, the payload bytes and asynq options. It wraps the payload in the JSON envelope, carries the caller's trace keys and enqueues with the caller's Rail, so the enqueue observes the caller's context and keeps the trace visible.

```go
info, err := asyncq.Enqueue(rail, "order:receipt", []byte(`{"orderId":"o-1"}`),
    asynq.Queue("critical"),
    asynq.MaxRetry(3),
    asynq.ProcessIn(30*time.Second),
)
if err != nil {
    return err
}
rail.Infof("enqueued %v to queue %v", info.ID, info.Queue)
```

`EnqueueJson` marshals a value first and then calls `Enqueue`, so a struct costs one call:

```go
_, err := asyncq.EnqueueJson(rail, "order:receipt:json", SendReceipt{OrderId: "o-1"}, asynq.Queue("critical"), asynq.MaxRetry(3))
```

Options are asynq's own, so delay, max retry, task id, uniqueness, timeout and retention all work as documented upstream. asynq's retry, timeout and archival defaults apply unchanged; tune them per task with an option or server-wide with `SetServerConfig`.

Enqueueing fails when the client is not initialized, when the envelope cannot be built, or when asynq rejects the enqueue. `EnqueueJson` also returns the marshal error.

## Task

The handler receives an `asyncq.Task`.

| Field | Type | Meaning |
|---|---|---|
| `Type` | `string` | asynq task type. |
| `Payload` | `[]byte` | Payload unwrapped from the envelope. |
| `ID` | `string` | Task id; empty when asynq has none. |
| `Queue` | `string` | Queue the task was read from; empty when asynq has none. |
| `RetryCount` | `int` | Retries so far; zero on the first run. |
| `MaxRetry` | `int` | Retry limit; zero when asynq has none. |

`Raw()` returns the original `*asynq.Task`, for `ResultWriter()` and any other asynq access the wrapper does not mirror.

## Trace Envelope

A task enqueued through a miso helper carries its trace inside the payload, because the pinned asynq has no task headers. Every task payload must be this envelope; there is no raw passthrough. The body is a JSON object:

```
{"trace":{...},"payload":"<base64 of the caller bytes>"}
```

| Element | Shape | Rule |
|---|---|---|
| `trace` | JSON object of string to string | Only keys from `flow.GetPropagationKeys()` are written; empty values are omitted. |
| `payload` | base64 standard string | The exact bytes the caller passed, or the marshalled JSON. |

On dispatch the wrapper restores only the propagation keys the process knows. An unknown key in an envelope is ignored, so an envelope cannot inject arbitrary context values.

A payload that is not a JSON object with a present base64 `payload` string — binary, `{}`, `null`, `{"payload":null}` — fails the task and is archived without retry. The handler does not run. `trace` is optional, and unknown keys are ignored.

## Server Configuration

`SetServerConfig` registers one hook that receives the config miso built, after the asyncq properties are applied and before `asynq.NewServer` fills asynq's own defaults. Use it for retry delay, error handling, aggregation or any other field on the config.

```go
asyncq.SetServerConfig(func(cfg *asynq.Config) {
    cfg.Concurrency = 8
    cfg.RetryDelayFunc = func(n int, e error, t *asynq.Task) time.Duration {
        return time.Duration(n) * time.Second
    }
})
```

A nil hook is ignored. A second call before bootstrap replaces the first. A call made after the config was built has no effect, and a producer-only service never builds one.

The server always gets a miso logger adapter, so asynq's own log lines reach miso logs. Returned handler errors are logged by a custom `ErrorHandler` with the task metadata and the trace restored from the task envelope, so a failure log shares the handler's trace id; an invalid envelope logs on a new Rail. Panics are logged by the handler wrapper.

## Shutdown

The server shutdown hook sits at `DefShutdownOrder-2` and is synchronous, so it blocks until in-flight tasks drain, up to `asyncq.shutdown-timeout`. The server stops accepting tasks before it returns.

The client has no shutdown hook. miso starts every shutdown hook before it awaits them, so a close at any order would race the HTTP server's asynchronous shutdown and could fail an in-flight request handler's enqueue. The client's pool stays open for those handlers and is released with the process, the same way `middleware/redis` never closes its client. Use the client normally until the process exits.

## Testing

```bash
go test ./middleware/asyncq/ -count=1
MISO_ASYNCQ_REDIS_TESTS=1 go test ./middleware/asyncq/ -count=1
```

The first runs without Redis. The second adds an end-to-end test against Redis at `127.0.0.1:6379`. `miso.PrepareTestEnv` consumes the bootstrap callbacks, so the gated test runs once per process; a repeat run skips instead of failing.

## Limits

The pin, its trade-offs and the conditions for lifting it are in [ADR 0002](../../../doc/adr/0002-asynq-v0.24.1-pin.md). Under the pin, asyncq has no task headers (the envelope replaces them), cannot take an existing Redis client (it opens its own pool, so a service using `middleware/redis` holds one extra), and ships no Inspector, health indicator, Prometheus metric or Scheduler management. Keep cron in `middleware/task`.

Everything asynq documents — options, retry backoff, archiving, Inspector — applies unchanged: [asynq package docs](https://pkg.go.dev/github.com/hibiken/asynq). For the surrounding lifecycle see [bootstrap.md](bootstrap.md).