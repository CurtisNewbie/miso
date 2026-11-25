package asyncq

import (
	"strings"
	"testing"
	"time"

	"github.com/curtisnewbie/miso/miso"
	"github.com/hibiken/asynq"
)

func TestParseQueues(t *testing.T) {
	got, err := parseQueues("default:1,critical:10")
	if err != nil {
		t.Fatalf("parseQueues returned error: %v", err)
	}
	if len(got) != 2 || got["default"] != 1 || got["critical"] != 10 {
		t.Fatalf("unexpected queues: %#v", got)
	}
}

func TestParseQueuesTrimsWhitespace(t *testing.T) {
	got, err := parseQueues(" default : 1 ,  high:5 ")
	if err != nil {
		t.Fatalf("parseQueues returned error: %v", err)
	}
	if len(got) != 2 || got["default"] != 1 || got["high"] != 5 {
		t.Fatalf("unexpected queues: %#v", got)
	}
}

func TestParseQueuesRejectsMalformedEntries(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"default", "default"},
		{"default:", "default:"},
		{":1", ":1"},
		{"default:1:2", "default:1:2"},
		{"default:abc", "default:abc"},
		{"", "asyncq.queues"},
		{"   ", "asyncq.queues"},
	}
	for _, c := range cases {
		_, err := parseQueues(c.raw)
		if err == nil {
			t.Fatalf("expected an error for %q", c.raw)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("error for %q must name the offending entry %q, got %v", c.raw, c.want, err)
		}
	}
}

func TestParseQueuesRejectsNonPositivePriority(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"default:0", "default:0"},
		{"default:-1", "default:-1"},
		{"default:1,low:0", "low:0"},
	}
	for _, c := range cases {
		_, err := parseQueues(c.raw)
		if err == nil {
			t.Fatalf("expected an error for %q", c.raw)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("error for %q must name the offending entry %q, got %v", c.raw, c.want, err)
		}
	}
}

func TestParseQueuesRejectsDuplicates(t *testing.T) {
	cases := []string{"default:1,default:2", "a:1, a:2"}
	for _, raw := range cases {
		if _, err := parseQueues(raw); err == nil {
			t.Fatalf("expected an error for duplicate queues in %q", raw)
		}
	}
}

func TestServerConfigDefaults(t *testing.T) {
	cfg, err := newServerConfig()
	if err != nil {
		t.Fatalf("newServerConfig returned error: %v", err)
	}
	if cfg.Concurrency != 0 {
		t.Fatalf("concurrency default mismatch: got %v want 0", cfg.Concurrency)
	}
	if len(cfg.Queues) != 1 || cfg.Queues["default"] != 1 {
		t.Fatalf("queues default mismatch: %#v", cfg.Queues)
	}
	if cfg.StrictPriority {
		t.Fatal("strict priority must default to false")
	}
	if cfg.ShutdownTimeout != 8*time.Second {
		t.Fatalf("shutdown timeout default mismatch: got %v want 8s", cfg.ShutdownTimeout)
	}
	if cfg.Logger == nil || cfg.ErrorHandler == nil {
		t.Fatal("miso logger and error handler must be set")
	}
}

func TestServerConfigUsesProps(t *testing.T) {
	oldConc := miso.GetPropInt(PropAsyncqConcurrency)
	oldQueues := miso.GetPropStr(PropAsyncqQueues)
	oldStrict := miso.GetPropBool(PropAsyncqStrictPriority)
	oldTimeout := miso.GetPropDuration(PropAsyncqShutdownTimeout)
	t.Cleanup(func() {
		miso.SetProp(PropAsyncqConcurrency, oldConc)
		miso.SetProp(PropAsyncqQueues, oldQueues)
		miso.SetProp(PropAsyncqStrictPriority, oldStrict)
		miso.SetProp(PropAsyncqShutdownTimeout, oldTimeout.String())
	})

	miso.SetProp(PropAsyncqConcurrency, 4)
	miso.SetProp(PropAsyncqQueues, "high:5, low:2")
	miso.SetProp(PropAsyncqStrictPriority, true)
	miso.SetProp(PropAsyncqShutdownTimeout, "30s")

	cfg, err := newServerConfig()
	if err != nil {
		t.Fatalf("newServerConfig returned error: %v", err)
	}
	if cfg.Concurrency != 4 {
		t.Fatalf("concurrency not applied: got %v want 4", cfg.Concurrency)
	}
	if len(cfg.Queues) != 2 || cfg.Queues["high"] != 5 || cfg.Queues["low"] != 2 {
		t.Fatalf("queues not applied: %#v", cfg.Queues)
	}
	if !cfg.StrictPriority {
		t.Fatal("strict priority not applied")
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Fatalf("shutdown timeout not applied: got %v want 30s", cfg.ShutdownTimeout)
	}
}

func TestServerConfigRejectsMalformedQueues(t *testing.T) {
	oldQueues := miso.GetPropStr(PropAsyncqQueues)
	t.Cleanup(func() { miso.SetProp(PropAsyncqQueues, oldQueues) })

	miso.SetProp(PropAsyncqQueues, "default:0")
	if _, err := newServerConfig(); err == nil {
		t.Fatal("expected malformed asyncq.queues to fail config assembly")
	}
}

func TestSetServerConfigHookAppliesAfterProps(t *testing.T) {
	m := newModule()
	m.setServerConfig(func(cfg *asynq.Config) {
		cfg.Concurrency = 7
		cfg.Queues["extra"] = 3
	})

	cfg, err := m.buildServerConfig()
	if err != nil {
		t.Fatalf("buildServerConfig returned error: %v", err)
	}
	if cfg.Concurrency != 7 {
		t.Fatalf("hook did not override props: got concurrency %v want 7", cfg.Concurrency)
	}
	if cfg.Queues["default"] != 1 || cfg.Queues["extra"] != 3 {
		t.Fatalf("hook must see the prop-derived queues and may add its own: %#v", cfg.Queues)
	}
}

func TestSetServerConfigNilIsIgnored(t *testing.T) {
	m := newModule()
	m.setServerConfig(nil)

	cfg, err := m.buildServerConfig()
	if err != nil {
		t.Fatalf("buildServerConfig returned error: %v", err)
	}
	if cfg.Concurrency != 0 {
		t.Fatalf("nil hook must leave the config unchanged, got concurrency %v", cfg.Concurrency)
	}
}

func TestSetServerConfigAfterBuildHasNoEffect(t *testing.T) {
	m := newModule()
	m.setServerConfig(func(cfg *asynq.Config) { cfg.Concurrency = 7 })
	if _, err := m.buildServerConfig(); err != nil {
		t.Fatalf("buildServerConfig returned error: %v", err)
	}

	m.setServerConfig(func(cfg *asynq.Config) { cfg.Concurrency = 9 })
	cfg, err := m.buildServerConfig()
	if err != nil {
		t.Fatalf("buildServerConfig returned error: %v", err)
	}
	if cfg.Concurrency == 9 {
		t.Fatal("a hook set after the config was built must be ignored")
	}
}
