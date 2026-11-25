package asyncq

import (
	"context"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/curtisnewbie/miso/errs"
	"github.com/curtisnewbie/miso/flow"
	"github.com/curtisnewbie/miso/miso"
	"github.com/curtisnewbie/miso/util/json"
	"github.com/hibiken/asynq"
)

func init() {
	miso.OnAppReady(asyncqServerOnReady)
}

// asyncqServerOnReady starts the worker once the app is ready: components are bootstrapped and
// PostServerBootstrap has finished, so a task never runs against half-initialized state.
func asyncqServerOnReady(rail flow.Rail) error {
	ok, err := asyncqServerBootstrapCondition(rail)
	if err != nil || !ok {
		return err
	}
	return asyncqServerBootstrap(rail)
}

// Task is the task handed to a miso handler: the asynq type name, the unwrapped payload and the
// metadata asynq knows at dispatch time.
type Task struct {
	Type       string
	Payload    []byte
	ID         string
	Queue      string
	RetryCount int
	MaxRetry   int
	raw        *asynq.Task
}

// Raw returns the original asynq task, for ResultWriter and other asynq access.
func (t Task) Raw() *asynq.Task {
	return t.raw
}

// RegisterHandler registers a Rail-first handler on the package's mux.
//
// typePattern is an asynq pattern: a task type matches it exactly, or by the longest registered
// prefix. Register the most specific pattern you need. A duplicate pattern panics, as asynq's
// ServeMux.Handle does.
func RegisterHandler(typePattern string, h func(rail flow.Rail, t Task) error) {
	m := module()
	m.getMux().Handle(typePattern, asynq.HandlerFunc(func(ctx context.Context, at *asynq.Task) error {
		return m.dispatch(ctx, at, h)
	}))
	m.countHandler()
}

// RegisterHandlerJson unmarshals the task payload into T before calling h. A payload that does not
// unmarshal fails the task.
func RegisterHandlerJson[T any](typePattern string, h func(rail flow.Rail, t Task, payload T) error) {
	RegisterHandler(typePattern, func(rail flow.Rail, t Task) error {
		var payload T
		if err := json.ParseJson(t.Payload, &payload); err != nil {
			rail.Errorf("Failed to unmarshal asyncq task payload, type: %v, id: %v, %v", t.Type, t.ID, err)
			return errs.Wrapf(err, "failed to unmarshal asyncq task '%v' payload", t.Type)
		}
		return h(rail, t, payload)
	})
}

// dispatch requires a valid envelope. A handler panic becomes an error, so a bad handler cannot
// take the worker process down.
func (m *asyncqModule) dispatch(ctx context.Context, at *asynq.Task, h func(rail flow.Rail, t Task) error) (err error) {
	rail := flow.NewRail(ctx)
	trace, payload, err := parseEnvelope(at.Payload())
	if trace != nil {
		rail = restoreTrace(rail, trace)
	}
	if err != nil {
		id, _ := asynq.GetTaskID(ctx)
		queue, _ := asynq.GetQueueName(ctx)
		rail.Errorf("Failed to parse asyncq envelope, type: %v, id: %v, queue: %v, %v", at.Type(), id, queue, err)
		return errs.Wrapf(asynq.SkipRetry, "invalid asyncq envelope, type: %v, %v", at.Type(), err)
	}

	t := Task{Type: at.Type(), Payload: payload, raw: at}
	t.ID, _ = asynq.GetTaskID(ctx)
	t.Queue, _ = asynq.GetQueueName(ctx)
	t.RetryCount, _ = asynq.GetRetryCount(ctx)
	t.MaxRetry, _ = asynq.GetMaxRetry(ctx)

	defer func() {
		if v := recover(); v != nil {
			rail.Errorf("Panic recovered in asyncq handler, type: %v, id: %v, %v\n%s", t.Type, t.ID, v, debug.Stack())
			err = errs.NewErrf("asyncq handler panic recovered, type: %v, %v", t.Type, v)
		}
	}()
	return h(rail, t)
}

func asyncqServerBootstrapCondition(rail flow.Rail) (bool, error) {
	return miso.GetPropBool(PropAsyncqEnabled) && module().hasHandlers(), nil
}

func asyncqServerBootstrap(rail flow.Rail) error {
	m := module()
	cfg, err := newServerConfig()
	if err != nil {
		return err
	}

	opt := asyncqRedisOpt()
	if err := pingRedis(rail, opt); err != nil {
		return err
	}

	srv := asynq.NewServer(opt, cfg)
	if err := srv.Start(m.getMux()); err != nil {
		return errs.Wrapf(err, "failed to start asyncq server")
	}
	m.setServer(srv)

	miso.AddOrderedShutdownHook(miso.DefShutdownOrder-2, func() {
		m.stopServer()
		miso.Debug("Asyncq server stopped")
	})

	rail.Infof("Asyncq server started")
	return nil
}

// SetServerConfig registers a hook applied to the asynq server config after the asyncq props and
// before the server is created. Nil is ignored; a call after the config was built has no effect.
func SetServerConfig(fn func(*asynq.Config)) {
	module().setServerConfig(fn)
}

func newServerConfig() (asynq.Config, error) {
	return module().buildServerConfig()
}

func (m *asyncqModule) buildServerConfig() (asynq.Config, error) {
	queues, err := parseQueues(miso.GetPropStr(PropAsyncqQueues))
	if err != nil {
		return asynq.Config{}, err
	}
	cfg := asynq.Config{
		Logger:          misoLogger{},
		ErrorHandler:    misoErrorHandler{},
		Concurrency:     miso.GetPropInt(PropAsyncqConcurrency),
		Queues:          queues,
		StrictPriority:  miso.GetPropBool(PropAsyncqStrictPriority),
		ShutdownTimeout: miso.GetPropDuration(PropAsyncqShutdownTimeout),
	}
	m.applyServerConfig(&cfg)
	return cfg, nil
}

func parseQueues(raw string) (map[string]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errs.NewErrf("asyncq.queues must not be empty")
	}

	queues := make(map[string]int)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		name, priority, ok := strings.Cut(entry, ":")
		name, priority = strings.TrimSpace(name), strings.TrimSpace(priority)
		if !ok || name == "" || priority == "" {
			return nil, errs.NewErrf("invalid asyncq.queues entry '%v', expected name:priority", entry)
		}
		p, err := strconv.Atoi(priority)
		if err != nil || p <= 0 {
			return nil, errs.NewErrf("invalid asyncq.queues entry '%v', priority must be a positive integer", entry)
		}
		if _, dup := queues[name]; dup {
			return nil, errs.NewErrf("duplicate asyncq.queues entry '%v'", entry)
		}
		queues[name] = p
	}
	return queues, nil
}

type misoLogger struct{}

func (misoLogger) Debug(args ...interface{}) { miso.Debug(args...) }
func (misoLogger) Info(args ...interface{})  { miso.Info(args...) }
func (misoLogger) Warn(args ...interface{})  { miso.Warn(args...) }
func (misoLogger) Error(args ...interface{}) { miso.Error(args...) }
func (misoLogger) Fatal(args ...interface{}) { miso.Fatal(args...) }

type misoErrorHandler struct{}

func restoreTrace(rail flow.Rail, trace map[string]string) flow.Rail {
	for _, k := range flow.GetPropagationKeys() {
		if v := trace[k]; v != "" {
			rail = rail.WithCtxVal(k, v)
		}
	}
	return rail
}

// taskRail builds the Rail for a failed task, restoring the envelope's trace keys when the payload
// is a valid envelope. taskRail only logs, so an invalid envelope falls back to a new Rail from ctx.
func taskRail(ctx context.Context, payload []byte) flow.Rail {
	rail := flow.NewRail(ctx)
	trace, _, _ := parseEnvelope(payload)
	if trace == nil {
		return rail
	}
	return restoreTrace(rail, trace)
}

func (misoErrorHandler) HandleError(ctx context.Context, task *asynq.Task, err error) {
	rail := taskRail(ctx, task.Payload())
	id, _ := asynq.GetTaskID(ctx)
	queue, _ := asynq.GetQueueName(ctx)
	retried, _ := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	rail.Errorf("Asyncq task failed, type: %v, id: %v, queue: %v, retry: %v/%v, %v", task.Type(), id, queue, retried, maxRetry, err)
}
