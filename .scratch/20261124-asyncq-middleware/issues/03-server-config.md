# 03: Server config surface and generated config docs

**What to build:** An operator tunes the asynq server from `conf.yml` without touching code:
concurrency, queue names and priorities, strict priority, and shutdown timeout. A code hook covers
the rest of asynq's server config. Bad queue config fails bootstrap with the offending entry named,
and the generated configuration table lists every asyncq prop.

**Blocked by:** 02 (server bootstrap must exist before its config can be applied).

**Status:** done

- [x] `asyncq.concurrency` defaults to 0 and passes through to asynq's own default.
- [x] `asyncq.queues` defaults to `default:1`; `name:priority` entries parse into the server queue map.
- [x] Malformed entries, non-positive priorities, and duplicate queue names fail bootstrap with an error naming the offending entry.
- [x] `asyncq.strict-priority` defaults to false and reaches the server config.
- [x] `asyncq.shutdown-timeout` defaults to 8s and reaches the server config.
- [x] `SetServerConfig` runs after props and before server creation; nil is ignored and late calls have no effect.
- [x] Unit tests cover valid parsing, whitespace, defaults, malformed entries, non-positive priority and duplicates.
- [x] `misoconfig` regenerates the config documentation and the asyncq rows appear with key, description and default.