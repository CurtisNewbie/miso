# 02: Consumer path — server, handlers, Rail, metadata

**What to build:** A consumer service registers handlers before bootstrap and processes queued tasks.
Each miso handler receives a `flow.Rail` restored from the envelope, the exact payload the producer
sent, and task metadata. Panics are logged with a stack and retried. Shutdown drains the server;
the client stays open for in-flight request handlers.

**Blocked by:** 01 (producer path provides the envelope, client and enqueue helpers used by the
end-to-end test).

**Status:** done

- [x] The server starts on `miso.OnAppReady`, only when enabled and at least one miso handler is registered; a producer-only service still starts no server.
- [x] `RegisterHandler` registers a `func(rail flow.Rail, t Task) error` on the shared mux; duplicate patterns panic as asynq does.
- [x] `RegisterHandlerJson[T]` unmarshals the payload into `T` and treats unmarshal failure as a task failure.
- [x] No raw handler path is exposed; a payload without a valid envelope fails the task.
- [x] `Task` exposes type, unwrapped payload, id, queue, retry count, max retry, and `Raw()`.
- [x] Envelope trace keys are restored into the Rail; unknown keys are ignored.
- [x] Handler returns errors unchanged; panics are recovered, logged with Rail and stack, and returned as errors.
- [x] asynq server logs route through miso, and its error handler logs with the task's Rail and metadata.
- [x] Server drain runs in a synchronous shutdown hook at `DefShutdownOrder-2`; no client close hook.
- [x] `MISO_ASYNCQ_REDIS_TESTS=1` runs an end-to-end test through `PrepareTestEnv` + public API: enqueue JSON, handler sees payload, non-empty trace id, and expected type/queue.
- [x] Without the env gate the package suite stays green.