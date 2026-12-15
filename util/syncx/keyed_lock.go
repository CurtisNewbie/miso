/*
Copyright 2018 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Modified from k8s.io/utils/keymutex/hashed.go: buckets are buffered channels
// instead of sync.Mutex so acquisition can be attempted with a timeout.

package syncx

import "time"

const defaultKeyedLockBuckets = 512

// KeyedLock serializes callers sharing a key using a fixed set of striped buckets.
type KeyedLock struct {
	buckets []chan struct{}
}

// NewKeyedLock returns a KeyedLock with the default 512 buckets.
func NewKeyedLock() *KeyedLock {
	return NewKeyedLockWithBuckets(defaultKeyedLockBuckets)
}

// NewKeyedLockWithBuckets returns a KeyedLock with the given bucket count; buckets <= 0 uses the default.
func NewKeyedLockWithBuckets(buckets int) *KeyedLock {
	if buckets <= 0 {
		buckets = defaultKeyedLockBuckets
	}
	bs := make([]chan struct{}, buckets)
	for i := range bs {
		bs[i] = make(chan struct{}, 1)
	}
	return &KeyedLock{buckets: bs}
}

func (l *KeyedLock) bucket(key string) chan struct{} {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	h := uint32(offset32)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= prime32
	}
	return l.buckets[h%uint32(len(l.buckets))]
}

func unlockBucket(b chan struct{}) func() {
	return func() { <-b }
}

// Lock blocks until key's bucket is acquired and returns the unlock function.
func (l *KeyedLock) Lock(key string) func() {
	b := l.bucket(key)
	b <- struct{}{}
	return unlockBucket(b)
}

// TimedLock acquires key's bucket within wait and returns the unlock function.
// It returns (nil, false) if wait elapses first; callers must not unlock a nil result.
// wait <= 0 tries immediately without waiting.
func (l *KeyedLock) TimedLock(key string, wait time.Duration) (func(), bool) {
	b := l.bucket(key)
	if wait <= 0 {
		select {
		case b <- struct{}{}:
			return unlockBucket(b), true
		default:
			return nil, false
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case b <- struct{}{}:
		return unlockBucket(b), true
	case <-timer.C:
		return nil, false
	}
}
