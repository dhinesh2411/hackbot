package httpapi

import (
	"sync"

	"github.com/google/uuid"
)

// Event is a server-sent event published to UI subscribers. ID is a monotonic
// per-process sequence used for SSE resume (Last-Event-ID / last_event_id).
type Event struct {
	ID           uint64     `json:"id,omitempty"`
	Type         string     `json:"type"`
	TaskID       *uuid.UUID `json:"task_id,omitempty"`
	EngagementID *uuid.UUID `json:"engagement_id,omitempty"`
	Data         any        `json:"data"`
}

type subscriber struct {
	ch           chan Event
	engagementID *uuid.UUID
	taskID       *uuid.UUID
}

// Broker is an in-process pub/sub fan-out for the approvals queue and task
// detail pages. It is intentionally single-instance: this phase runs one
// backend process (documented in docs/ARCHITECTURE.md). It retains a bounded
// event ring so a reconnecting SSE client can replay from its last event id.
type Broker struct {
	mu     sync.Mutex
	nextID uint64
	ring   []Event
	max    int
	subs   map[int]*subscriber
	next   int
}

// NewBroker returns an empty broker.
func NewBroker() *Broker {
	return &Broker{subs: map[int]*subscriber{}, max: 2000}
}

// Subscribe registers a filtered listener without replay (legacy/test use).
func (b *Broker) Subscribe(engagementID, taskID *uuid.UUID) (<-chan Event, func()) {
	ch, _, cancel := b.subscribe(engagementID, taskID, 0, false)
	return ch, cancel
}

// SubscribeFrom registers a listener and returns buffered matching events with
// ID > lastID, followed by live events on the channel.
func (b *Broker) SubscribeFrom(engagementID, taskID *uuid.UUID, lastID uint64) (<-chan Event, []Event, func()) {
	return b.subscribe(engagementID, taskID, lastID, true)
}

func (b *Broker) subscribe(engagementID, taskID *uuid.UUID, lastID uint64, replay bool) (<-chan Event, []Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var replayEvents []Event
	if replay {
		for _, ev := range b.ring {
			if ev.ID > lastID && eventMatches(engagementID, taskID, ev) {
				replayEvents = append(replayEvents, ev)
			}
		}
	}
	id := b.next
	b.next++
	sub := &subscriber{
		ch:           make(chan Event, 256),
		engagementID: engagementID,
		taskID:       taskID,
	}
	b.subs[id] = sub
	cancel := func() {
		b.mu.Lock()
		if s, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(s.ch)
		}
		b.mu.Unlock()
	}
	return sub.ch, replayEvents, cancel
}

// Publish assigns an event id, appends it to the replay ring, and delivers it
// to matching subscribers without blocking.
func (b *Broker) Publish(ev Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	ev.ID = b.nextID
	b.ring = append(b.ring, ev)
	if b.max > 0 && len(b.ring) > b.max {
		b.ring = b.ring[len(b.ring)-b.max:]
	}
	for _, sub := range b.subs {
		if !eventMatches(sub.engagementID, sub.taskID, ev) {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			// Dropped for this slow client; the next reconnect replays from
			// its last event id if the event is still in the ring.
		}
	}
}

func eventMatches(engagementID, taskID *uuid.UUID, ev Event) bool {
	if taskID != nil {
		return ev.TaskID != nil && *ev.TaskID == *taskID
	}
	if engagementID != nil {
		return ev.EngagementID != nil && *ev.EngagementID == *engagementID
	}
	return true
}

func matches(sub *subscriber, ev Event) bool {
	return eventMatches(sub.engagementID, sub.taskID, ev)
}

// SubscriberCount is exposed for tests/metrics.
func (b *Broker) SubscriberCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}
