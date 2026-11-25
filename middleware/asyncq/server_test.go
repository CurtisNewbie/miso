package asyncq

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/curtisnewbie/miso/flow"
	"github.com/curtisnewbie/miso/miso"
	"github.com/curtisnewbie/miso/util/json"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// resetAsyncqModuleForTest closes the client and server, clears the handler and config state and
// installs a fresh mux. The module lives in the global app store, so it is reset in place. The
// client is nil afterwards, so a second gated run starts without one.
func resetAsyncqModuleForTest(t *testing.T) {
	t.Helper()
	m := module()
	m.stopServer()
	if err := m.close(); err != nil {
		t.Logf("failed to close asyncq client during reset: %v", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.client = nil
	m.handlerCount = 0
	m.serverConfig = nil
	m.serverConfigApplied = false
	m.mux = asynq.NewServeMux()
}

// prepareAsyncqTest gives each test a clean module, both before it runs and after it ends.
func prepareAsyncqTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { resetAsyncqModuleForTest(t) })
	resetAsyncqModuleForTest(t)
}

func unitEnvelope(t *testing.T, payload []byte) []byte {
	t.Helper()
	env, err := buildEnvelope(flow.EmptyRail(), payload)
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}
	return env
}

func TestMuxIsNonNil(t *testing.T) {
	if module().getMux() == nil {
		t.Fatal("expected a non-nil shared mux")
	}
}

func TestRegisterHandlerDuplicatePatternPanics(t *testing.T) {
	prepareAsyncqTest(t)
	module().getMux().Handle("unit:dup", asynq.HandlerFunc(func(context.Context, *asynq.Task) error { return nil }))

	defer func() {
		if v := recover(); v == nil {
			t.Fatal("expected RegisterHandler to panic on a duplicate pattern")
		}
	}()
	RegisterHandler("unit:dup", func(rail flow.Rail, t Task) error { return nil })
}

func TestHandlerReceivesUnwrappedPayloadAndRestoredTrace(t *testing.T) {
	prepareAsyncqTest(t)
	producer := flow.EmptyRail().
		WithCtxVal(flow.XTraceId, "trace-consume").
		WithCtxVal(flow.XSpanId, "span-consume")
	payload := []byte(`{"id":7}`)
	env, err := buildEnvelope(producer, payload)
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}

	got := make(chan Task, 1)
	var gotTrace, gotSpan string
	RegisterHandler("unit:unwrap", func(rail flow.Rail, t Task) error {
		gotTrace = rail.TraceId()
		gotSpan = rail.SpanId()
		got <- t
		return nil
	})

	task := asynq.NewTask("unit:unwrap", env)
	if err := module().getMux().ProcessTask(context.Background(), task); err != nil {
		t.Fatalf("ProcessTask returned error: %v", err)
	}

	select {
	case t2 := <-got:
		if string(t2.Payload) != string(payload) {
			t.Fatalf("payload mismatch: got %q want %q", t2.Payload, payload)
		}
		if t2.Type != "unit:unwrap" {
			t.Fatalf("type mismatch: got %q", t2.Type)
		}
		if t2.Raw() != task {
			t.Fatal("Raw() must return the dispatched asynq task")
		}
	default:
		t.Fatal("handler was not called")
	}
	if gotTrace != "trace-consume" {
		t.Fatalf("trace id not restored, got %q", gotTrace)
	}
	if gotSpan != "span-consume" {
		t.Fatalf("span id not restored, got %q", gotSpan)
	}
}

func TestDispatchRejectsNonEnvelopePayload(t *testing.T) {
	prepareAsyncqTest(t)
	called := false
	RegisterHandler("unit:no-envelope", func(rail flow.Rail, t Task) error {
		called = true
		return nil
	})

	payloads := [][]byte{
		[]byte(`{"a":1}`),
		{0x00, 0x01, 0xff},
		[]byte(`{}`),
		[]byte(`null`),
		[]byte(`{"payload":null}`),
		[]byte(`{"payload":""}x`),
	}
	for _, payload := range payloads {
		err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:no-envelope", payload))
		if err == nil {
			t.Fatalf("expected a non-envelope payload %q to fail the task", payload)
		}
		if !errors.Is(err, asynq.SkipRetry) {
			t.Fatalf("a non-envelope payload must be archived, not retried, got %v", err)
		}
	}
	if called {
		t.Fatal("handler must not be called for a payload without a valid envelope")
	}
}

func TestEnvelopeUnknownTraceKeyIsIgnored(t *testing.T) {
	prepareAsyncqTest(t)
	body, err := json.WriteJson(map[string]any{
		"trace": map[string]string{
			flow.XTraceId: "trace-known",
			"X-Unknown":   "leaked",
		},
		"payload": "aGVsbG8=",
	})
	if err != nil {
		t.Fatalf("failed to build envelope: %v", err)
	}
	env := body

	var unknown any = "unset"
	var traceId string
	RegisterHandler("unit:unknown-key", func(rail flow.Rail, t Task) error {
		traceId = rail.TraceId()
		unknown = rail.CtxValue("X-Unknown")
		return nil
	})

	if err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:unknown-key", env)); err != nil {
		t.Fatalf("ProcessTask returned error: %v", err)
	}
	if traceId != "trace-known" {
		t.Fatalf("trace id not restored, got %q", traceId)
	}
	if unknown != nil {
		t.Fatalf("unknown envelope key must be ignored, got %v", unknown)
	}
}

func TestHandlerPanicIsRecoveredAndReturnedAsError(t *testing.T) {
	prepareAsyncqTest(t)
	RegisterHandler("unit:panic", func(rail flow.Rail, t Task) error {
		panic("boom")
	})

	err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:panic", unitEnvelope(t, []byte("x"))))
	if err == nil {
		t.Fatal("expected a panic to be converted into an error")
	}
	if !strings.Contains(err.Error(), "panic") {
		t.Fatalf("expected a panic error, got %v", err)
	}
}

func TestHandlerErrorIsReturnedUnchanged(t *testing.T) {
	prepareAsyncqTest(t)
	errSentinel := errors.New("handler sentinel")
	RegisterHandler("unit:skip-retry", func(rail flow.Rail, t Task) error {
		return asynq.SkipRetry
	})
	RegisterHandler("unit:plain-err", func(rail flow.Rail, t Task) error {
		return errSentinel
	})

	if err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:skip-retry", unitEnvelope(t, []byte("x")))); !errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("expected SkipRetry unchanged, got %v", err)
	}
	if err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:plain-err", unitEnvelope(t, []byte("x")))); !errors.Is(err, errSentinel) {
		t.Fatalf("expected the handler error unchanged, got %v", err)
	}
}

func TestMalformedEnvelopeIsReturnedAsError(t *testing.T) {
	prepareAsyncqTest(t)
	called := false
	RegisterHandler("unit:malformed", func(rail flow.Rail, t Task) error {
		called = true
		return nil
	})

	err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:malformed", []byte("{not-json")))
	if err == nil {
		t.Fatal("expected a malformed envelope to fail the task")
	}
	if !errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("a malformed envelope must be archived, not retried, got %v", err)
	}
	if called {
		t.Fatal("handler must not be called for a malformed envelope")
	}
}

func TestRegisterHandlerJsonUnmarshalFailureFailsTask(t *testing.T) {
	prepareAsyncqTest(t)
	type demo struct {
		Name string `json:"name"`
	}

	called := false
	RegisterHandlerJson("unit:json-bad", func(rail flow.Rail, t Task, p demo) error {
		called = true
		return nil
	})

	err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:json-bad", unitEnvelope(t, []byte("not json"))))
	if err == nil {
		t.Fatal("expected an unmarshal failure to fail the task")
	}
	if called {
		t.Fatal("handler must not be called when the payload cannot be unmarshalled")
	}

	var received demo
	RegisterHandlerJson("unit:json-good", func(rail flow.Rail, t Task, p demo) error {
		received = p
		return nil
	})
	if err := module().getMux().ProcessTask(context.Background(), asynq.NewTask("unit:json-good", unitEnvelope(t, []byte(`{"name":"widget"}`)))); err != nil {
		t.Fatalf("ProcessTask returned error: %v", err)
	}
	if received.Name != "widget" {
		t.Fatalf("payload not unmarshalled, got %+v", received)
	}
}

func TestServerBootstrapConditionRequiresHandler(t *testing.T) {
	prepareAsyncqTest(t)
	oldEnabled := miso.GetPropBool(PropAsyncqEnabled)
	t.Cleanup(func() { miso.SetProp(PropAsyncqEnabled, oldEnabled) })
	miso.SetProp(PropAsyncqEnabled, true)

	ok, err := asyncqServerBootstrapCondition(flow.EmptyRail())
	if err != nil {
		t.Fatalf("asyncqServerBootstrapCondition returned error: %v", err)
	}
	if ok {
		t.Fatal("the server must not activate without a miso handler")
	}

	RegisterHandler("unit:gate", func(rail flow.Rail, t Task) error { return nil })

	ok, err = asyncqServerBootstrapCondition(flow.EmptyRail())
	if err != nil {
		t.Fatalf("asyncqServerBootstrapCondition returned error: %v", err)
	}
	if !ok {
		t.Fatal("the server must activate after RegisterHandler")
	}
}

func TestBootstrapWithoutRedisEnabledFails(t *testing.T) {
	prepareAsyncqTest(t)
	oldAsyncq := miso.GetPropBool(PropAsyncqEnabled)
	oldRedis := miso.GetPropBool(propRedisEnabled)
	t.Cleanup(func() {
		miso.SetProp(PropAsyncqEnabled, oldAsyncq)
		miso.SetProp(propRedisEnabled, oldRedis)
	})
	miso.SetProp(PropAsyncqEnabled, true)
	miso.SetProp(propRedisEnabled, false)

	err := asyncqBootstrap(flow.EmptyRail())
	if err == nil {
		t.Fatal("expected bootstrap to reject redis.enabled=false")
	}
	if !strings.Contains(err.Error(), "redis.enabled") {
		t.Fatalf("error must name the missing precondition, got %v", err)
	}
}

func TestServerBootstrapReportsMalformedQueues(t *testing.T) {
	prepareAsyncqTest(t)
	oldQueues := miso.GetPropStr(PropAsyncqQueues)
	t.Cleanup(func() { miso.SetProp(PropAsyncqQueues, oldQueues) })
	const entry = "default:0"
	miso.SetProp(PropAsyncqQueues, entry)

	err := asyncqServerBootstrap(flow.EmptyRail())
	if err == nil {
		t.Fatal("expected malformed asyncq.queues to fail bootstrap")
	}
	if !strings.Contains(err.Error(), entry) {
		t.Fatalf("error must name the offending entry %q, got %v", entry, err)
	}
}

func TestErrorHandlerRailRestoresEnvelopeTrace(t *testing.T) {
	producer := flow.EmptyRail().
		WithCtxVal(flow.XTraceId, "trace-fail").
		WithCtxVal(flow.XSpanId, "span-fail")
	env, err := buildEnvelope(producer, []byte(`{"id":1}`))
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}

	rail := taskRail(context.Background(), env)
	if rail.TraceId() != "trace-fail" {
		t.Fatalf("failure rail trace id not restored, got %q", rail.TraceId())
	}
	if rail.SpanId() != "span-fail" {
		t.Fatalf("failure rail span id not restored, got %q", rail.SpanId())
	}

	fresh := taskRail(context.Background(), []byte("{bad"))
	if fresh.TraceId() == "" {
		t.Fatal("a malformed envelope must still log with a fresh rail trace id")
	}
}

func requireAsyncqRedis(t *testing.T) {
	t.Helper()
	if os.Getenv("MISO_ASYNCQ_REDIS_TESTS") != "1" {
		t.Skip("set MISO_ASYNCQ_REDIS_TESTS=1 to run against a live Redis")
	}
}

// deleteAsyncqTestQueue removes every Redis key for a run-scoped queue, including asynq's processed
// counters, so a task left by one run cannot leak into the next one.
func deleteAsyncqTestQueue(t *testing.T, queue string) {
	t.Helper()
	opt := asyncqRedisOpt()
	rdb := redis.NewClient(&redis.Options{
		Addr:     opt.Addr,
		Username: opt.Username,
		Password: opt.Password,
		DB:       opt.DB,
	})
	defer func() {
		if err := rdb.Close(); err != nil {
			t.Logf("failed to close asyncq cleanup client: %v", err)
		}
	}()

	ctx := context.Background()
	var keys []string
	iter := rdb.Scan(ctx, 0, "asynq:{"+queue+"}:*", 100).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		t.Logf("failed to scan asyncq test queue %q keys: %v", queue, err)
		return
	}
	if len(keys) > 0 {
		if err := rdb.Del(ctx, keys...).Err(); err != nil {
			t.Logf("failed to delete asyncq test queue %q keys: %v", queue, err)
		}
	}
	if err := rdb.SRem(ctx, "asynq:queues", queue).Err(); err != nil {
		t.Logf("failed to remove asyncq test queue %q from the queue set: %v", queue, err)
	}
}

func TestConsumerEndToEnd(t *testing.T) {
	requireAsyncqRedis(t)

	type payload struct {
		Name string `json:"name"`
		Qty  int    `json:"qty"`
	}
	type received struct {
		task    Task
		payload payload
		traceId string
	}

	run := strconv.FormatInt(time.Now().UnixNano(), 10)
	typename := "asyncq:test:consume:" + run
	queueName := "asyncq-test-" + run

	oldRedisEnabled := miso.GetPropBool(propRedisEnabled)
	oldRedisAddr := miso.GetPropStr(propRedisAddress)
	oldRedisPort := miso.GetPropStr(propRedisPort)
	oldAsyncqEnabled := miso.GetPropBool(PropAsyncqEnabled)
	oldQueues := miso.GetPropStr(PropAsyncqQueues)
	t.Cleanup(func() {
		miso.SetProp(propRedisEnabled, oldRedisEnabled)
		miso.SetProp(propRedisAddress, oldRedisAddr)
		miso.SetProp(propRedisPort, oldRedisPort)
		miso.SetProp(PropAsyncqEnabled, oldAsyncqEnabled)
		miso.SetProp(PropAsyncqQueues, oldQueues)
	})

	miso.SetProp(propRedisEnabled, true)
	miso.SetProp(propRedisAddress, "127.0.0.1")
	miso.SetProp(propRedisPort, "6379")
	miso.SetProp(PropAsyncqEnabled, true)
	miso.SetProp(PropAsyncqQueues, queueName+":1")

	// Registered before prepareAsyncqTest, so it runs after the module reset stopped the server.
	t.Cleanup(func() { deleteAsyncqTestQueue(t, queueName) })
	prepareAsyncqTest(t)

	got := make(chan received, 1)
	RegisterHandlerJson(typename, func(rail flow.Rail, task Task, p payload) error {
		got <- received{task: task, payload: p, traceId: rail.TraceId()}
		return nil
	})

	rail := miso.PrepareTestEnv(t)
	// PrepareTestEnv consumes the bootstrap callbacks, so a second run in the same process has no
	// client. Skip instead of failing; the gated test is meant to run once per process (-count=1).
	if module().getClient() == nil {
		t.Skip("asyncq bootstrap already consumed in this process; run the gated test with -count=1")
	}
	// PrepareTestEnv stops before OnAppReady, so start the worker through the ready callback.
	if err := asyncqServerOnReady(rail); err != nil {
		t.Fatalf("failed to start the asyncq server: %v", err)
	}

	info, err := EnqueueJson(rail, typename, payload{Name: "widget", Qty: 3}, asynq.Queue(queueName))
	if err != nil {
		t.Fatalf("EnqueueJson returned error: %v", err)
	}
	if info.Type != typename {
		t.Fatalf("enqueued type mismatch: got %q want %q", info.Type, typename)
	}
	if info.Queue != queueName {
		t.Fatalf("enqueued queue mismatch: got %q want %q", info.Queue, queueName)
	}

	select {
	case r := <-got:
		if r.payload.Name != "widget" || r.payload.Qty != 3 {
			t.Fatalf("handler got wrong payload: %+v", r.payload)
		}
		if len(r.task.Payload) == 0 {
			t.Fatal("handler must receive the marshalled payload")
		}
		if r.task.Type != typename {
			t.Fatalf("task type mismatch: got %q want %q", r.task.Type, typename)
		}
		if r.task.Queue != queueName {
			t.Fatalf("task queue mismatch: got %q want %q", r.task.Queue, queueName)
		}
		if r.task.ID == "" {
			t.Fatal("handler task must carry a non-empty id")
		}
		if r.task.RetryCount != 0 {
			t.Fatalf("first delivery retry count mismatch: got %v want 0", r.task.RetryCount)
		}
		if r.task.MaxRetry != 25 {
			t.Fatalf("task max retry mismatch: got %v want 25", r.task.MaxRetry)
		}
		if r.traceId == "" {
			t.Fatal("handler rail must carry a non-empty trace id")
		}
		if r.traceId != rail.TraceId() {
			t.Fatalf("trace id not propagated: got %q want %q", r.traceId, rail.TraceId())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for the handler to process the task")
	}
}
