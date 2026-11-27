---
name: miso
description: "Use the miso Go framework for backend microservices. Use when a project imports github.com/curtisnewbie/miso, or when working on miso components, endpoints, or framework conventions."
---

# Miso Framework

Component-based Go microservices framework with ordered bootstrap lifecycle, distributed tracing, and pluggable middleware architecture.

## Core Concepts

miso is a Go framework for building microservices with:

- **Component Bootstrap** - Ordered component lifecycle (L1→L2→L3→L4) for clean initialization
- **Distributed Tracing** - Rail context for request tracing and structured logging
- **Distributed Tasks** - Cron-based scheduling with master-worker architecture using Redis
- **Web Server** - Gin integration with automatic error handling and API documentation
- **Database Middleware** - GORM integration with MySQL/SQLite support
- **Configuration Management** - Viper-based config with type-safe property constants
- **Error Handling** - Structured error types with context and stack traces
- **HTTP Client** - Service discovery and HTTP client utilities

## Layering

A miso service has three layers. The project's existing convention picks the package names, so
read the tree before adding a package: a new file belongs beside the code it resembles, not in a
directory this skill names.

- **Web / API layer** — the HTTP surface: route registration, the `// misoapi-http: ...`
  comment, handler functions, and usually the request/response DTOs. Common homes are
  `internal/web` and a root `api` package that only holds DTOs.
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

**Rail (Tracing & Logging):** [rail.md](references/rail.md)
- Rail creation, span lifecycle, trace propagation, logging methods

**Bootstrap (Component Lifecycle):** [bootstrap.md](references/bootstrap.md)
- Order levels, component registration, lifecycle callbacks, shutdown hooks

**Web Development:** [web-development.md](references/web-development.md)
- Routing, API patterns, middleware, misoapi code generation

**Database:** [database.md](references/database.md)
- GORM usage, transactions, migrations, dbquery API, recommended default DDL schema

**Configuration:** [configuration.md](references/configuration.md)
- Viper-based config, property constants, default values

**Error Handling:** [error-handling.md](references/error-handling.md)
- Error types, wrapping, logging patterns with Rail

**Distributed Tasks:** [distributed-tasks.md](references/distributed-tasks.md)
- Cron scheduling, master-worker pattern, task queues, hooks

**Service Discovery:** [service-discovery.md](references/service-discovery.md)
- Nacos/Consul service registration, HTTP client with service discovery

**HTTP Proxy:** [http-proxy.md](references/http-proxy.md)
- HttpProxy reverse proxy, filter pipeline, AddConfDynAccessFilter config-driven dynamic access control (whitelist, bearer/basic/remote auth)

**CLI Tools:** [cmd-tools.md](references/cmd-tools.md)
- misogen, misoapi, misocurl, misopatch, misoconfig

**Health Checks:** [health-checks.md](references/health-checks.md)
- Health indicators, status monitoring

**Deployment (plain binary):** [deployment.md](references/deployment.md)
- `appctl` start/stop/restart/status by pidfile, graceful SIGTERM shutdown with timeout, detached logs, atomic binary replacement

**Validation:** [validation.md](references/validation.md)
- Struct validation rules, custom error messages, recursive validation

**Performance Monitoring:** [performance-monitoring.md](references/performance-monitoring.md)
- pprof profiling, FlightRecorder traces, gops inspection

**Caching:** [caching.md](references/caching.md)
- Local cache, TTL cache, Redis cache, cache patterns

**Redis API:** [redis.md](references/redis.md)
- Raw Redis operations, hash/list/set, distributed locks, scripting

**Kafka:** [kafka.md](references/kafka.md)
- Produce/consume messages, listener semantics, partition ordering, trace propagation

**RabbitMQ:** [rabbitmq.md](references/rabbitmq.md)
- Exchange/queue/binding registration, event bus, listeners and QoS, confirm-mode publishing, connection and consumer channel lifecycle, delayed redelivery

**Asyncq:** [asyncq.md](references/asyncq.md)
- Redis task queue on asynq, producer/consumer bootstrap split, Rail-first handlers, JSON enqueue helpers, trace envelope

**Utility Middleware:** [middleware-utils.md](references/middleware-utils.md)
- crypto, JWT, expr, Lua, money, ZooKeeper leader election

**Util Packages:** [util.md](references/util.md)
- atom.Time (always use instead of time.Time), json, strutil, slutil, retry, randutil, IDs, async, osutil, testutil, flags, excel, copyutil

**Prometheus Metrics:** [prometheus.md](references/prometheus.md)
- Histogram/Counter/HistogramVec/CounterVec constructors, client outbound metrics, HistTimer/VecTimer, scrape endpoint config, Push Gateway

**Testing:** [testing.md](references/testing.md)
- miso.PrepareTestEnv test bootstrap, conf.yml discovery, InTestEnv, database testing with transaction + rollback cleanup, testutil fixtures

**Golang Coding Practice:** [golang-coding-practice.md](references/golang-coding-practice.md)
- Defer close resources, never panic, compile regexp once, functional options, shutdown-aware tasks, lock-based concurrency protection

**Code Review Checklist:** [code-review-checklist.md](references/code-review-checklist.md)
- Repeated mistakes to walk through when reviewing a diff or PR: `rail` over `rail.Context()`, `errs` over `fmt.Errorf`, `ErrX.New()` over returning `ErrX`, `redis.Set` over `redis.GetRedis().Set`, `dbquery` over `GetMySQL().Raw`, `atom.Time` over `time.Time`, no panics in business code
