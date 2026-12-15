// Seam: syncx.KeyedLock public API (NewKeyedLock, NewKeyedLockWithBuckets, Lock, TimedLock).
package syncx

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type timedLockResult struct {
	unlock func()
	ok     bool
}

func updateMax(max *atomic.Int32, cur int32) {
	for {
		prev := max.Load()
		if cur <= prev || max.CompareAndSwap(prev, cur) {
			return
		}
	}
}

func runSerializationStress(t *testing.T, iterations, workers, perWorker int, newLock func() *KeyedLock, keys []string) {
	t.Helper()
	for iter := 0; iter < iterations; iter++ {
		l := newLock()
		var active, maxActive, completed atomic.Int32
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < perWorker; i++ {
					unlock := l.Lock(keys[(w+i)%len(keys)])
					cur := active.Add(1)
					updateMax(&maxActive, cur)
					completed.Add(1)
					active.Add(-1)
					unlock()
				}
			}(w)
		}
		wg.Wait()
		if got := maxActive.Load(); got != 1 {
			t.Fatalf("iteration %d: max concurrent = %d, want 1", iter, got)
		}
		if got, want := completed.Load(), int32(workers*perWorker); got != want {
			t.Fatalf("iteration %d: completed = %d, want %d", iter, got, want)
		}
	}
}

func expectTimedLockFailures(t *testing.T, l *KeyedLock, key string, wait time.Duration, workers int, timeout time.Duration, label string) {
	t.Helper()
	start := make(chan struct{})
	results := make(chan timedLockResult, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			u, ok := l.TimedLock(key, wait)
			results <- timedLockResult{unlock: u, ok: ok}
		}()
	}
	close(start)

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for i := 0; i < workers; i++ {
		select {
		case res := <-results:
			if res.ok {
				t.Errorf("%s: TimedLock returned ok=true", label)
			}
			if res.unlock != nil {
				t.Errorf("%s: TimedLock returned non-nil unlock", label)
			}
		case <-timer.C:
			t.Fatalf("%s: TimedLock callers did not return", label)
		}
	}
	wg.Wait()
}

func TestKeyedLockSameKeySerializes(t *testing.T) {
	l := NewKeyedLock()
	unlock := l.Lock("same")

	acquired := make(chan struct{})
	go func() {
		u := l.Lock("same")
		close(acquired)
		u()
	}()

	select {
	case <-acquired:
		t.Fatal("second Lock on same key acquired while first held")
	case <-time.After(50 * time.Millisecond):
	}

	unlock()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("second Lock on same key not released after unlock")
	}
}

func TestKeyedLockSameKeyExclusivityStress(t *testing.T) {
	runSerializationStress(t, 5, 16, 20, NewKeyedLock, []string{"same"})
}

func TestKeyedLockBucketCollisionSerializes(t *testing.T) {
	runSerializationStress(t, 5, 12, 20, func() *KeyedLock {
		return NewKeyedLockWithBuckets(1)
	}, []string{"alpha", "beta", "gamma", "delta"})
}

func TestKeyedLockMultiKeySafety(t *testing.T) {
	const (
		numKeys   = 4
		workers   = 8
		perWorker = 25
	)
	l := NewKeyedLockWithBuckets(1024)

	keys := make([]string, 0, numKeys)
	held := make([]func(), 0, numKeys)
	for i := 0; len(keys) < numKeys && i < 10000; i++ {
		key := "key-" + strconv.Itoa(i)
		unlock, ok := l.TimedLock(key, 0)
		if !ok {
			continue
		}
		keys = append(keys, key)
		held = append(held, unlock)
	}
	for _, unlock := range held {
		unlock()
	}
	if len(keys) != numKeys {
		t.Fatalf("found %d distinct buckets, want %d", len(keys), numKeys)
	}

	counts := make([]int, numKeys)
	var wg sync.WaitGroup
	for ki, key := range keys {
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(k int, key string) {
				defer wg.Done()
				for i := 0; i < perWorker; i++ {
					unlock := l.Lock(key)
					counts[k]++
					unlock()
				}
			}(ki, key)
		}
	}
	wg.Wait()
	for ki := range keys {
		if got, want := counts[ki], workers*perWorker; got != want {
			t.Fatalf("key %d count = %d, want %d", ki, got, want)
		}
	}

	acquired := make(chan struct{}, numKeys)
	release := make(chan struct{})
	var holders sync.WaitGroup
	for _, key := range keys {
		holders.Add(1)
		go func(key string) {
			defer holders.Done()
			unlock := l.Lock(key)
			acquired <- struct{}{}
			<-release
			unlock()
		}(key)
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for seen := 0; seen < numKeys; {
		select {
		case <-acquired:
			seen++
		case <-timer.C:
			close(release)
			holders.Wait()
			t.Fatalf("only %d of %d distinct keys acquired concurrently", seen, numKeys)
		}
	}
	close(release)
	holders.Wait()
}

func TestKeyedLockTimedLockFreeKey(t *testing.T) {
	l := NewKeyedLock()
	unlock, ok := l.TimedLock("free", time.Second)
	if !ok {
		t.Fatal("TimedLock on free key returned ok=false")
	}
	if unlock == nil {
		t.Fatal("TimedLock on free key returned nil unlock")
	}
	unlock()
}

func TestKeyedLockTimedLockHeldKeyTimesOut(t *testing.T) {
	l := NewKeyedLock()
	unlock := l.Lock("held")
	defer unlock()

	gotUnlock, ok := l.TimedLock("held", 30*time.Millisecond)
	if ok {
		t.Fatal("TimedLock on held key returned ok=true")
	}
	if gotUnlock != nil {
		t.Fatal("TimedLock timeout returned non-nil unlock")
	}
}

func TestKeyedLockTimedLockConcurrentWaiters(t *testing.T) {
	l := NewKeyedLock()
	unlockHeld := l.Lock("held")
	expectTimedLockFailures(t, l, "held", 50*time.Millisecond, 16, 2*time.Second, "concurrent waiters")
	unlockHeld()

	unlock, ok := l.TimedLock("held", 0)
	if !ok || unlock == nil {
		t.Fatalf("key not free after timed-out waiters: ok=%v unlockNil=%v", ok, unlock == nil)
	}
	unlock()

	done := make(chan struct{})
	go func() {
		u := l.Lock("held")
		u()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Lock blocked after timed-out callers")
	}
}

func TestKeyedLockTimedLockReleasedBeforeTimeout(t *testing.T) {
	l := NewKeyedLock()
	unlockHeld := l.Lock("key")

	started := make(chan struct{})
	results := make(chan timedLockResult, 1)
	go func() {
		close(started)
		u, ok := l.TimedLock("key", 2*time.Second)
		results <- timedLockResult{unlock: u, ok: ok}
	}()
	<-started
	unlockHeld()

	select {
	case res := <-results:
		if !res.ok {
			t.Fatal("TimedLock returned ok=false when released before timeout")
		}
		if res.unlock == nil {
			t.Fatal("TimedLock returned nil unlock with ok=true")
		}
		res.unlock()
	case <-time.After(3 * time.Second):
		t.Fatal("TimedLock did not acquire after release")
	}
}

func TestKeyedLockTimedLockNonPositiveWaitIsImmediate(t *testing.T) {
	for name, wait := range map[string]time.Duration{
		"zero":     0,
		"negative": -time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			l := NewKeyedLock()

			unlock, ok := l.TimedLock("free", wait)
			if !ok {
				t.Fatal("TimedLock on free key returned ok=false")
			}
			if unlock == nil {
				t.Fatal("TimedLock on free key returned nil unlock")
			}
			unlock()

			held := l.Lock("held")
			defer held()

			gotUnlock, ok := l.TimedLock("held", wait)
			if ok {
				t.Fatal("TimedLock on held key returned ok=true")
			}
			if gotUnlock != nil {
				t.Fatal("TimedLock on held key returned non-nil unlock")
			}
		})
	}
}

func TestKeyedLockTimedLockNonPositiveContention(t *testing.T) {
	const workers = 16
	for name, wait := range map[string]time.Duration{
		"zero":     0,
		"negative": -time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("held", func(t *testing.T) {
				l := NewKeyedLock()
				unlockHeld := l.Lock("held")
				defer unlockHeld()
				expectTimedLockFailures(t, l, "held", wait, workers, 2*time.Second, "held key")
			})

			t.Run("free", func(t *testing.T) {
				l := NewKeyedLock()
				start := make(chan struct{})
				release := make(chan struct{})
				results := make(chan timedLockResult, workers)
				var wg sync.WaitGroup
				for i := 0; i < workers; i++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						u, ok := l.TimedLock("free", wait)
						results <- timedLockResult{unlock: u, ok: ok}
						if ok {
							<-release
							if u != nil {
								u()
							}
						}
					}()
				}
				close(start)

				timer := time.NewTimer(2 * time.Second)
				defer timer.Stop()
				successes := 0
				for i := 0; i < workers; i++ {
					select {
					case res := <-results:
						if res.ok {
							successes++
							if res.unlock == nil {
								t.Error("TimedLock on free key returned nil unlock with ok=true")
							}
						}
					case <-timer.C:
						close(release)
						wg.Wait()
						t.Fatal("TimedLock with non-positive wait blocked on free key")
					}
				}
				close(release)
				wg.Wait()
				if successes != 1 {
					t.Fatalf("TimedLock succeeded %d times, want 1", successes)
				}
			})
		})
	}
}

func TestKeyedLockDefaultAndNonPositiveBuckets(t *testing.T) {
	for name, l := range map[string]*KeyedLock{
		"default":          NewKeyedLock(),
		"zero buckets":     NewKeyedLockWithBuckets(0),
		"negative buckets": NewKeyedLockWithBuckets(-1),
	} {
		t.Run(name, func(t *testing.T) {
			u := l.Lock("key")
			if u == nil {
				t.Fatal("Lock returned nil unlock")
			}
			u()
			u2 := l.Lock("key")
			if u2 == nil {
				t.Fatal("Lock returned nil unlock after release")
			}
			u2()
		})
	}
}
