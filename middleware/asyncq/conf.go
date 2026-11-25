package asyncq

import "github.com/curtisnewbie/miso/miso"

// misoconfig-section: Asyncq Configuration
const (
	// misoconfig-prop: enable the asyncq Redis task queue | false
	PropAsyncqEnabled = "asyncq.enabled"

	// misoconfig-prop: number of concurrent workers, 0 uses asynq's CPU-count default | 0
	PropAsyncqConcurrency = "asyncq.concurrency"

	// misoconfig-prop: comma-separated queue name:priority entries | default:1
	PropAsyncqQueues = "asyncq.queues"

	// misoconfig-prop: serve queues strictly by priority | false
	PropAsyncqStrictPriority = "asyncq.strict-priority"

	// misoconfig-prop: max time to drain in-flight tasks on shutdown | 8s
	PropAsyncqShutdownTimeout = "asyncq.shutdown-timeout"
)

// misoconfig-default-start
func init() {
	miso.SetDefProp(PropAsyncqEnabled, false)
	miso.SetDefProp(PropAsyncqConcurrency, 0)
	miso.SetDefProp(PropAsyncqQueues, "default:1")
	miso.SetDefProp(PropAsyncqStrictPriority, false)
	miso.SetDefProp(PropAsyncqShutdownTimeout, "8s")
}

// misoconfig-default-end

// Read-only inputs owned by middleware/redis; asyncq reads them without importing that package.
const (
	propRedisEnabled  = "redis.enabled"
	propRedisAddress  = "redis.address"
	propRedisPort     = "redis.port"
	propRedisUsername = "redis.username"
	propRedisPassword = "redis.password"
	propRedisDatabase = "redis.database"
)

// asyncq reads redis.* without importing middleware/redis, so mirror the connection defaults here.
// A service that imports only asyncq then still dials localhost:6379. redis.enabled keeps no
// default: enabling asyncq must make the operator enable redis explicitly.
func init() {
	miso.SetDefProp(propRedisAddress, "localhost")
	miso.SetDefProp(propRedisPort, 6379)
	miso.SetDefProp(propRedisDatabase, 0)
}
