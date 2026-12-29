package worker

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
)

func TestEventQueueCloseDrainsPendingEventsInOrder(t *testing.T) {
	queue := newEventQueue()
	for sequence := range 4 {
		queue.Push(Event{
			Kind:          "text_chunk",
			PublicPayload: json.RawMessage(strconv.Itoa(sequence)),
		})
	}
	for sequence := range 2 {
		event, ok := queue.Next(t.Context())
		if !ok {
			t.Fatalf("event %d: queue closed", sequence)
		}
		if got, want := string(event.PublicPayload), strconv.Itoa(sequence); got != want {
			t.Fatalf("event %d payload = %q, want %q", sequence, got, want)
		}
	}
	for sequence := 4; sequence < 6; sequence++ {
		queue.Push(Event{
			Kind:          "text_chunk",
			PublicPayload: json.RawMessage(strconv.Itoa(sequence)),
		})
	}
	queue.Close()
	queue.Push(Event{Kind: "late"})

	for sequence := 2; sequence < 6; sequence++ {
		event, ok := queue.Next(t.Context())
		if !ok {
			t.Fatalf("event %d: queue closed", sequence)
		}
		if event.Kind != "text_chunk" {
			t.Fatalf("event %d kind = %q, want text_chunk", sequence, event.Kind)
		}
		if got, want := string(event.PublicPayload), strconv.Itoa(sequence); got != want {
			t.Fatalf("event %d payload = %q, want %q", sequence, got, want)
		}
	}
	_, ok := queue.Next(t.Context())
	if ok {
		t.Fatal("queue returned an event after close and drain")
	}
}

func TestEventQueueDiscardClearsPendingEvents(t *testing.T) {
	queue := newEventQueue()
	queue.Push(Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"text":"held"}`)})
	queue.Discard()
	queue.Push(Event{Kind: "late"})

	_, ok := queue.Next(t.Context())
	if ok {
		t.Fatal("discarded queue returned an event")
	}
}

func TestEventQueueStopWakesWaitingConsumer(t *testing.T) {
	tests := map[string]func(*eventQueue){
		"close":   (*eventQueue).Close,
		"discard": (*eventQueue).Discard,
	}
	for name, stop := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				queue := newEventQueue()
				done := make(chan bool)
				go func() {
					_, ok := queue.Next(context.Background())
					done <- ok
				}()
				synctest.Wait()

				stop(queue)
				if ok := <-done; ok {
					t.Fatal("waiting consumer received an event after stop")
				}
			})
		})
	}
}

func TestEventQueueNextStopsWhenContextIsCanceled(t *testing.T) {
	queue := newEventQueue()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, ok := queue.Next(ctx)
	if ok {
		t.Fatal("canceled consumer received an event")
	}
}

func TestEventQueueStopsDeliveryWhenSlowConsumerExceedsEventBudget(t *testing.T) {
	queue := newEventQueue()
	event := Event{Kind: "text_chunk", PublicPayload: eventPayloadOfSize(64 << 10)}
	attempts := maxQueuedEventBytes/len(event.PublicPayload) + 2

	exhausted := false
	for range attempts {
		if queue.Push(event) {
			exhausted = true
			break
		}
	}
	if !exhausted {
		t.Fatalf("queued %d bytes without exhausting the %d byte budget",
			attempts*len(event.PublicPayload), maxQueuedEventBytes)
	}
	if _, ok := queue.Next(t.Context()); ok {
		t.Fatal("queue delivered an event after the budget was exhausted")
	}
	if queue.Push(event) {
		t.Fatal("queue reported the event budget exhausted more than once")
	}
}

func TestEventQueueKeepsDeliveringWhenConsumerDrainsEachEvent(t *testing.T) {
	queue := newEventQueue()
	event := Event{Kind: "text_chunk", PublicPayload: eventPayloadOfSize(64 << 10)}

	for sequence := range 4*maxQueuedEventBytes/len(event.PublicPayload) + 8 {
		if queue.Push(event) {
			t.Fatalf("event %d exhausted the budget while the consumer kept up", sequence)
		}
		if _, ok := queue.Next(t.Context()); !ok {
			t.Fatalf("event %d: queue closed", sequence)
		}
	}
}

func TestEventQueueDeliversASingleEventLargerThanTheBudget(t *testing.T) {
	queue := newEventQueue()
	event := Event{Kind: "text_chunk", PublicPayload: eventPayloadOfSize(maxQueuedEventBytes + 1)}

	if queue.Push(event) {
		t.Fatal("an empty queue rejected an event larger than the backlog budget")
	}
	delivered, ok := queue.Next(t.Context())
	if !ok {
		t.Fatal("queue closed instead of delivering an oversized event")
	}
	if got, want := len(delivered.PublicPayload), len(event.PublicPayload); got != want {
		t.Fatalf("payload length = %d, want %d", got, want)
	}
}

func eventPayloadOfSize(size int) json.RawMessage {
	return json.RawMessage(`{"text":"` + strings.Repeat("x", size) + `"}`)
}
