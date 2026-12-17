package pluginsdk

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestLimiterCancellationAndIndependentPools(t *testing.T) {
	var l Limiter[int]
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	release, err := l.Acquire(ctx, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.Acquire(ctx, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	other()
	waiting, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := l.Acquire(waiting, 1, 1); result <- err }()
	for {
		l.mu.Lock()
		n := l.queues[1].waiting.Len()
		l.mu.Unlock()
		if n == 1 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("waiter never queued")
		}
		runtime.Gosched()
	}
	cancel()
	if err := <-result; Code(err) != CodeCallCancelled {
		t.Fatalf("cancellation: %v", err)
	}
	release()
	if len(l.queues) != 0 {
		t.Fatal("leaked queue")
	}
}

func TestLimiterHandoff(t *testing.T) {
	var l Limiter[string]
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 80)
	var counter int
	for range cap(done) {
		go func() {
			release, err := l.Acquire(ctx, "pool", 1)
			if err == nil {
				counter++
				release()
			}
			done <- err
		}()
	}
	for range cap(done) {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if counter != cap(done) {
		t.Fatal(counter)
	}
}
