---
name: miso
description: "Use the miso Go framework for backend microservices. Use when a project imports github.com/curtisnewbie/miso, or when working on miso components, endpoints, or framework conventions."
---

# Miso Framework

Component-based Go microservices framework: ordered bootstrap lifecycle, Rail tracing, and pluggable middleware over Gin, GORM (MySQL/SQLite), Viper config, Redis, RabbitMQ/Kafka, cron tasks and Prometheus.

## Layering

A miso service has three layers. The project's existing convention picks the package names, so
read the tree before adding a package: a new file belongs beside the code it resembles, not in a
directory this skill names.

- **Web / API layer** — the HTTP surface: endpoint declarations as `// misoapi-*` annotations on
  handlers, the handler functions, and usually the request/response DTOs. `misoapi` turns those
  annotations into `RegisterApi`, which `PrepareWebServer` calls; regenerate its output and
  `doc/api.md` in the same change whenever a handler, its DTO or its annotation moves. Common homes
  are `internal/web` and a root `api` package that only holds DTOs.
- **Domain layer** — also called business or operation layer: the code that does the actual
  work, organized by domain rather than by technical role. `internal/order` owns everything an
  order does (create, update, cancel); `internal/storage` owns storage. Exported functions take
  `rail miso.Rail` and their dependencies (`db *gorm.DB`) as parameters instead of reaching for
  globals.
- **Data layer** — queries and repositories. Two styles, both common:
  - a dedicated data-access package (`internal/repo`, `internal/dal`, `internal/ds`, ...) that
    the domain layer depends on;
  - repositories inside the domain package (`order_repository.go`,
    `order_item_repository.go`), so the package owns its own queries.

  Follow whichever style the project already uses. Mixing both in one project is the mistake,
  not either choice.

  Queries go through `dbquery.NewQuery(rail, db)`; the raw `*gorm.DB` is for `AutoMigrate` and
  wiring, not for statements.

Keep handlers thin: decode the request, resolve the caller, call one domain function, return its
result. Business rules live in the domain layer even when the data layer is a separate package.

## Project Layout

`main.go` calls `miso.BootstrapServer(os.Args)` and holds nothing else. misogen scaffolds:

```
internal/server/    // bootstrap wiring: callbacks, hooks, listeners
internal/config/    // prop constants, defaults, config structs
internal/web/       // route registration, PrepareWebServer
internal/repo/      // data access, for the separate-package style
internal/domain/    // domain logic
```

`internal/repo` and `internal/domain` are empty placeholders. A small service usually collapses
them into one package per domain directly under `internal/`, data access included. A root `api`
package for DTOs is also common. See [cmd-tools.md](references/cmd-tools.md).

## Quick Reference

Open the reference that matches the task.

- **Rail** — tracing, logging, span lifecycle, trace propagation: [rail.md](references/rail.md)
- **Bootstrap** — component order levels, registration, lifecycle callbacks, shutdown hooks: [bootstrap.md](references/bootstrap.md)
- **Web** — routing, handlers, middleware, misoapi code generation: [web-development.md](references/web-development.md)
- **Database** — queries go through `dbquery`, never a raw `*gorm.DB`; GORM, transactions, migrations, DDL: [database.md](references/database.md)
- **Configuration** — Viper props, constants, defaults: [configuration.md](references/configuration.md)
- **Errors** — `errs` types, wrapping, Rail logging: [error-handling.md](references/error-handling.md)
- **Distributed Tasks** — cron, master-worker, task queues, hooks: [distributed-tasks.md](references/distributed-tasks.md)
- **Service Discovery** — Nacos/Consul registration, discovery HTTP client: [service-discovery.md](references/service-discovery.md)
- **HTTP Proxy** — reverse proxy, filter pipeline, `AddConfDynAccessFilter` dynamic access (whitelist, bearer/basic/remote auth): [http-proxy.md](references/http-proxy.md)
- **CLI Tools** — misogen, misoapi, misocurl, misopatch, misoconfig: [cmd-tools.md](references/cmd-tools.md)
- **Health Checks** — indicators, status monitoring: [health-checks.md](references/health-checks.md)
- **Deployment** — `appctl` start/stop/restart/status by pidfile, graceful SIGTERM shutdown with timeout, detached logs, atomic binary replacement: [deployment.md](references/deployment.md)
- **Validation** — `valid` struct rules, custom messages, recursive: [validation.md](references/validation.md)
- **Performance** — pprof, FlightRecorder, gops: [performance-monitoring.md](references/performance-monitoring.md)
- **Caching** — LocalCache, TTLCache, Redis cache: [caching.md](references/caching.md)
- **Redis** — raw ops, hash/list/set, distributed locks, scripting: [redis.md](references/redis.md)
- **Kafka** — produce/consume, listener semantics, partition ordering, trace: [kafka.md](references/kafka.md)
- **RabbitMQ** — exchange/queue/binding, event bus, listeners/QoS, confirm publish, redelivery: [rabbitmq.md](references/rabbitmq.md)
- **Asyncq** — Redis task queue on asynq, producer/consumer split, JSON enqueue, trace envelope: [asyncq.md](references/asyncq.md)
- **Utility Middleware** — crypto, JWT, expr, Lua, money, ZooKeeper leader election: [middleware-utils.md](references/middleware-utils.md)
- **Util** — atom.Time (always over time.Time), json, strutil, slutil, retry, randutil, IDs, async, osutil, testutil, flags, excel, copyutil: [util.md](references/util.md)
- **Prometheus** — Histogram/Counter/HistogramVec/CounterVec constructors, client metrics, timers, scrape config, Push Gateway: [prometheus.md](references/prometheus.md)
- **Testing** — `PrepareTestEnv`, conf.yml discovery, transactional cleanup, testutil: [testing.md](references/testing.md)
- **Go Practice** — defer close, never panic, compile regexp once, functional options, shutdown-aware tasks, locks: [golang-coding-practice.md](references/golang-coding-practice.md)
- **Code Review** — recurring mistakes to walk in a diff (`rail` over `rail.Context()`, `errs` over `fmt.Errorf`, `ErrX.New()` over returning `ErrX`, `redis.Set` over `GetRedis().Set`, `dbquery` over `GetMySQL().Raw`, `atom.Time` over `time.Time`, no panics in business code): [code-review-checklist.md](references/code-review-checklist.md)
