package asyncq

import (
	"fmt"
	"sync"

	"github.com/curtisnewbie/miso/errs"
	"github.com/curtisnewbie/miso/flow"
	"github.com/curtisnewbie/miso/miso"
	"github.com/curtisnewbie/miso/util/json"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

var module = miso.InitAppModuleFunc(newModule)

func init() {
	miso.RegisterBootstrapCallback(miso.ComponentBootstrap{
		Name:      "Bootstrap Asyncq",
		Bootstrap: asyncqBootstrap,
		Condition: asyncqBootstrapCondition,
		Order:     miso.BootstrapOrderL2,
	})
}

type asyncqModule struct {
	mu           *sync.RWMutex
	client       *asynq.Client
	server       *asynq.Server
	mux          *asynq.ServeMux
	handlerCount int

	serverConfig        func(*asynq.Config)
	serverConfigApplied bool
}

func newModule() *asyncqModule {
	return &asyncqModule{mu: &sync.RWMutex{}, mux: asynq.NewServeMux()}
}

func (m *asyncqModule) getMux() *asynq.ServeMux {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mux
}

func (m *asyncqModule) countHandler() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlerCount++
}

func (m *asyncqModule) hasHandlers() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.handlerCount > 0
}

func (m *asyncqModule) getClient() *asynq.Client {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client
}

func (m *asyncqModule) setClient(c *asynq.Client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.client = c
}

// close releases the client for test resets. The app never closes it: the connection pool is
// released with the process, as middleware/redis does.
func (m *asyncqModule) close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil {
		return nil
	}
	c := m.client
	m.client = nil
	return c.Close()
}

func (m *asyncqModule) setServer(s *asynq.Server) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.server = s
}

func (m *asyncqModule) setServerConfig(fn func(*asynq.Config)) {
	if fn == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.serverConfigApplied {
		return
	}
	m.serverConfig = fn
}

func (m *asyncqModule) applyServerConfig(cfg *asynq.Config) {
	m.mu.Lock()
	if m.serverConfigApplied {
		m.mu.Unlock()
		return
	}
	m.serverConfigApplied = true
	fn := m.serverConfig
	m.mu.Unlock()
	if fn != nil {
		fn(cfg)
	}
}

func (m *asyncqModule) stopServer() {
	m.mu.Lock()
	s := m.server
	m.server = nil
	m.mu.Unlock()
	if s != nil {
		s.Shutdown()
	}
}

func asyncqBootstrapCondition(rail flow.Rail) (bool, error) {
	return miso.GetPropBool(PropAsyncqEnabled), nil
}

func asyncqBootstrap(rail flow.Rail) error {
	if !miso.GetPropBool(propRedisEnabled) {
		return errs.NewErrf("asyncq requires redis.enabled=true")
	}

	opt := asyncqRedisOpt()
	if err := pingRedis(rail, opt); err != nil {
		return err
	}

	m := module()
	m.setClient(asynq.NewClient(opt))

	// No shutdown close hook: miso starts every shutdown hook before awaiting them, so a close here
	// would race the HTTP drain. The client pool is released with the process, as middleware/redis
	// does; the server drain hook stays synchronous and blocks until drained.
	rail.Infof("Asyncq client initialized, redis: %v", opt.Addr)
	return nil
}

func asyncqRedisOpt() asynq.RedisClientOpt {
	return asynq.RedisClientOpt{
		Addr:     fmt.Sprintf("%s:%s", miso.GetPropStr(propRedisAddress), miso.GetPropStr(propRedisPort)),
		Username: miso.GetPropStr(propRedisUsername),
		Password: miso.GetPropStr(propRedisPassword),
		DB:       miso.GetPropInt(propRedisDatabase),
	}
}

func pingRedis(rail flow.Rail, opt asynq.RedisClientOpt) error {
	rdb, ok := opt.MakeRedisClient().(*redis.Client)
	if !ok {
		return errs.NewErrf("asyncq: unsupported redis client type")
	}
	defer func() {
		if err := rdb.Close(); err != nil {
			rail.Warnf("Failed to close asyncq ping client, %v", err)
		}
	}()
	if err := rdb.Ping(rail).Err(); err != nil {
		return errs.Wrapf(err, "ping redis failed")
	}
	return nil
}

// Enqueue wraps payload and the current trace values into the miso envelope and enqueues them.
func Enqueue(rail flow.Rail, typename string, payload []byte, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	client := module().getClient()
	if client == nil {
		return nil, errs.NewErrf("asyncq client is not initialized")
	}

	wrapped, err := buildEnvelope(rail, payload)
	if err != nil {
		return nil, err
	}
	return client.EnqueueContext(rail, asynq.NewTask(typename, wrapped), opts...)
}

// EnqueueJson marshals v, then enqueues it like Enqueue.
func EnqueueJson(rail flow.Rail, typename string, v any, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	payload, err := json.WriteJson(v)
	if err != nil {
		return nil, errs.Wrapf(err, "failed to marshal asyncq task '%v'", typename)
	}
	return Enqueue(rail, typename, payload, opts...)
}
