# asynq v0.24.1 pin

## Context

`middleware/asyncq` adapts asynq's Redis task queue for miso. The repo pins `github.com/redis/go-redis/v9` at v9.0.3, and every Redis user in the repo builds on that version. asynq v0.24.1 requires that same version. asynq v0.26.0 adds task headers and constructors that accept an existing Redis client, but it requires go-redis v9.14.1 or newer, which would force a repo-wide bump.

## Decision

Pin asynq v0.24.1. Two parts of the adapter follow from that version and are not free choices.

asyncq builds its own asynq Redis client from the existing `redis.*` properties. v0.24.1 has no constructor that accepts a client, so the package cannot share the connection pool in `middleware/redis`. `redis.enabled` stays a precondition, but asyncq never imports that package.

Trace context travels in a JSON envelope inside the payload: an object with a `trace` map and a base64 `payload`. There is no prefix. v0.24.1 has no task headers, so the payload is the only place to put the values. Every task must be this body, so a producer that is not miso has to write it too.

## Consequences

go-redis stays at v9.0.3 for the whole repo, and no other middleware changes.

A producer-only service that also uses `middleware/redis` holds two connection pools, one for its own Redis work and one for the asynq client. A consumer adds the client pool plus the server's own connection, for three pools in total.

Queues are miso-only. A consumer that is not a miso asyncq handler sees the JSON envelope, and no raw enqueue path exists.

The envelope carries no format version. Producers and consumers deploy together, so a wire change ships in one release; a task written by an older version is expected to have drained before the new one reads the queue.

Handlers see the unwrapped payload, so the envelope stays inside the package. A producer that is not miso must write the envelope.

Task headers stay unavailable until the pin moves. Features that would use them have to work through the envelope instead.

## Alternatives

asynq v0.26.0 was the obvious upgrade. It gives task headers and `NewClientFromRedisClient` plus `NewServerFromRedisClient`, which would let asyncq share the existing pool. It also needs go-redis v9.14.1 or newer across the repo, which is a larger change than this middleware justifies.

Sharing a Redis client on v0.24.1 cannot be done without upstream support. Reimplementing asynq's connection handling or vendoring a patched copy would put asyncq on a fork it has to maintain.

Hand-wiring asynq in each service is what this package replaces. It would repeat the Redis config, trace propagation, panic recovery and shutdown order that asyncq now owns.

A separate trace field beside the payload is not possible, because v0.24.1 has nowhere to put one.

## Revisit

Move to v0.26.0 or later when a repo-wide go-redis bump to v9.14.1 or newer is acceptable. Then trace can use task headers, the client and server can be built from `middleware/redis`'s client, and the envelope can be removed once tasks written by the old version have drained. Until then the envelope reader stays, so a task enqueued before the upgrade still runs.