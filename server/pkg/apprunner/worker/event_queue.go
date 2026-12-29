package worker

import (
	"context"
	"sync"
)

const maxQueuedEventBytes = 4 << 20

type eventQueue struct {
	mu     sync.Mutex
	events []Event
	head   int
	bytes  int
	notify chan struct{}
	closed bool
}

func newEventQueue() *eventQueue {
	return &eventQueue{notify: make(chan struct{}, 1)}
}

// Push reports whether this event overran the byte budget. Overrunning discards
// the queue and closes it, so later pushes return false and the overrun is
// reported exactly once; a lone event larger than the budget is still delivered.
func (q *eventQueue) Push(event Event) (overran bool) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	if q.bytes > 0 && q.bytes+len(event.PublicPayload) > maxQueuedEventBytes {
		q.discardLocked()
		q.mu.Unlock()
		q.signal()
		return true
	}
	if q.head > 0 && len(q.events) == cap(q.events) {
		remaining := copy(q.events, q.events[q.head:])
		clear(q.events[remaining:])
		q.events = q.events[:remaining]
		q.head = 0
	}
	q.events = append(q.events, event)
	q.bytes += len(event.PublicPayload)
	q.mu.Unlock()
	q.signal()
	return false
}

func (q *eventQueue) Next(ctx context.Context) (Event, bool) {
	for {
		q.mu.Lock()
		if q.head < len(q.events) {
			event := q.events[q.head]
			q.events[q.head] = Event{}
			q.head++
			q.bytes -= len(event.PublicPayload)
			if q.head == len(q.events) {
				if q.closed {
					q.events = nil
				} else {
					q.events = q.events[:0]
				}
				q.head = 0
			}
			q.mu.Unlock()
			return event, true
		}
		if q.closed {
			q.mu.Unlock()
			return Event{}, false
		}
		q.mu.Unlock()

		select {
		case <-ctx.Done():
			return Event{}, false
		case <-q.notify:
		}
	}
}

func (q *eventQueue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

func (q *eventQueue) Discard() {
	q.mu.Lock()
	q.discardLocked()
	q.mu.Unlock()
	q.signal()
}

func (q *eventQueue) discardLocked() {
	q.events = nil
	q.head = 0
	q.bytes = 0
	q.closed = true
}

func (q *eventQueue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}
