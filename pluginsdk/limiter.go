package pluginsdk

import (
	"container/list"
	"context"
	"sync"
)

// Limiter shares a concurrency budget between handlers of a Plugin Instance.
// The zero value is ready to use. Each key has its own FIFO; waiting consumes
// no slot. Changes to a limit take effect on the next acquisition.
type Limiter[K comparable] struct {
	mu     sync.Mutex
	queues map[K]*slotQueue
}

type slotQueue struct {
	active, limit int
	waiting       list.List
}

func (q *slotQueue) dispatch() {
	for q.active < q.limit && q.waiting.Len() > 0 {
		ready := q.waiting.Remove(q.waiting.Front()).(chan struct{})
		q.active++
		close(ready)
	}
}

// Acquire returns a release function to call exactly once on success.
func (l *Limiter[K]) Acquire(ctx context.Context, key K, limit int) (func(), error) {
	if limit < 1 {
		return nil, ErrCode(CodeBadArguments, "concurrency limit must be positive")
	}
	if err := ctx.Err(); err != nil {
		return nil, contextCallError(err)
	}
	l.mu.Lock()
	if l.queues == nil {
		l.queues = make(map[K]*slotQueue)
	}
	q := l.queues[key]
	if q == nil {
		q = &slotQueue{}
		l.queues[key] = q
	}
	q.limit = limit
	q.dispatch()
	release := func() {
		l.mu.Lock()
		q.active--
		q.dispatch()
		if q.active == 0 {
			delete(l.queues, key)
		}
		l.mu.Unlock()
	}
	if q.active < limit {
		q.active++
		l.mu.Unlock()
		return release, nil
	}
	ready := make(chan struct{})
	item := q.waiting.PushBack(ready)
	l.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		l.mu.Lock()
		select {
		case <-ready: // A concurrent release already reserved this slot.
		default:
			q.waiting.Remove(item)
			l.mu.Unlock()
			return nil, contextCallError(ctx.Err())
		}
		l.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, contextCallError(err)
	}
	return release, nil
}
