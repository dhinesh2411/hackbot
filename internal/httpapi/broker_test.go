package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBrokerReplayResume(t *testing.T) {
	b := NewBroker()
	task := uuid.New()
	b.Publish(Event{Type: "one", TaskID: &task, Data: map[string]any{"n": 1}})
	b.Publish(Event{Type: "two", TaskID: &task, Data: map[string]any{"n": 2}})

	ch, replay, cancel := b.SubscribeFrom(nil, &task, 1)
	defer cancel()
	if len(replay) != 1 || replay[0].Type != "two" || replay[0].ID != 2 {
		t.Fatalf("replay = %+v", replay)
	}
	b.Publish(Event{Type: "three", TaskID: &task, Data: map[string]any{"n": 3}})
	select {
	case ev := <-ch:
		if ev.Type != "three" || ev.ID != 3 {
			t.Fatalf("live event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("live event missing")
	}
}

func TestBrokerLegacySubscribeDoesNotReplay(t *testing.T) {
	b := NewBroker()
	task := uuid.New()
	b.Publish(Event{Type: "old", TaskID: &task})
	ch, cancel := b.Subscribe(nil, &task)
	defer cancel()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected replay %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}
