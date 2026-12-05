// Package logbuf keeps a bounded in-memory log ring and fans new entries out to
// SSE subscribers. It deliberately forwards to a base slog.Handler (stdout) so
// the container log remains the durable copy.
package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Entry is one captured log record.
type Entry struct {
	Seq     uint64         `json:"seq"`
	Time    time.Time      `json:"time"`
	Level   string         `json:"level"`
	Message string         `json:"message"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// Buffer is the ring + pub/sub hub.
type Buffer struct {
	mu      sync.Mutex
	entries []Entry
	max     int
	subs    map[int]chan Entry
	next    int
	nextSeq uint64
}

// New returns a buffer holding at most max entries.
func New(max int) *Buffer {
	if max <= 0 {
		max = 2000
	}
	return &Buffer{max: max, subs: map[int]chan Entry{}}
}

// Append stores an entry and publishes it without blocking.
func (b *Buffer) Append(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextSeq++
	e.Seq = b.nextSeq
	b.entries = append(b.entries, e)
	if len(b.entries) > b.max {
		b.entries = b.entries[len(b.entries)-b.max:]
	}
	for _, ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// Filter narrows a snapshot/stream.
type Filter struct {
	MinLevel     slog.Level
	Query        string
	TaskIDs      map[string]bool // nil = no task filter
	EngagementID string
}

// Matches reports whether an entry passes the filter.
func Matches(f Filter, e Entry) bool { return f.match(e) }

func (f Filter) match(e Entry) bool {
	if e.Level == "" {
		return false
	}
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(e.Level)); err != nil {
		lvl = slog.LevelInfo
	}
	if lvl < f.MinLevel {
		return false
	}
	if f.Query != "" {
		q := strings.ToLower(f.Query)
		if !strings.Contains(strings.ToLower(e.Message), q) {
			found := false
			for _, v := range e.Attrs {
				if strings.Contains(strings.ToLower(toString(v)), q) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	if f.TaskIDs != nil {
		tid, _ := e.Attrs["task_id"].(string)
		eid, _ := e.Attrs["engagement_id"].(string)
		if !(f.TaskIDs[tid] || (f.EngagementID != "" && eid == f.EngagementID)) {
			return false
		}
	} else if f.EngagementID != "" {
		eid, _ := e.Attrs["engagement_id"].(string)
		if eid != f.EngagementID {
			return false
		}
	}
	return true
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// Snapshot returns the most recent matching entries, oldest → newest.
func (b *Buffer) Snapshot(limit int, f Filter) []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit <= 0 || limit > len(b.entries) {
		limit = len(b.entries)
	}
	out := make([]Entry, 0, limit)
	for _, e := range b.entries {
		if f.match(e) {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Subscribe returns a channel of new matching entries (legacy/no replay).
func (b *Buffer) Subscribe() (<-chan Entry, func()) {
	ch, _, cancel := b.subscribe(0, false)
	return ch, cancel
}

// SubscribeFrom returns buffered entries with Seq > lastSeq plus a live channel.
func (b *Buffer) SubscribeFrom(lastSeq uint64) (<-chan Entry, []Entry, func()) {
	return b.subscribe(lastSeq, true)
}

func (b *Buffer) subscribe(lastSeq uint64, replay bool) (<-chan Entry, []Entry, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var replayEntries []Entry
	if replay {
		for _, e := range b.entries {
			if e.Seq > lastSeq {
				replayEntries = append(replayEntries, e)
			}
		}
	}
	id := b.next
	b.next++
	ch := make(chan Entry, 256)
	b.subs[id] = ch
	cancel := func() {
		b.mu.Lock()
		if c, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(c)
		}
		b.mu.Unlock()
	}
	return ch, replayEntries, cancel
}

// Handler is a slog.Handler that mirrors records into a Buffer.
type Handler struct {
	base  slog.Handler
	buf   *Buffer
	attrs []slog.Attr
	group string
}

// NewHandler wraps base and captures records.
func NewHandler(base slog.Handler, buf *Buffer) *Handler {
	return &Handler{base: base, buf: buf}
}

func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.base.Enabled(ctx, l)
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	e := Entry{Time: r.Time, Level: r.Level.String(), Message: r.Message, Attrs: map[string]any{}}
	prefix := h.group
	for _, a := range h.attrs {
		putAttr(e.Attrs, prefix, a)
	}
	r.Attrs(func(a slog.Attr) bool {
		putAttr(e.Attrs, prefix, a)
		return true
	})
	if len(e.Attrs) == 0 {
		e.Attrs = nil
	}
	h.buf.Append(e)
	return h.base.Handle(ctx, r)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	cp.base = h.base.WithAttrs(attrs)
	cp.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	return &cp
}

func (h *Handler) WithGroup(name string) slog.Handler {
	cp := *h
	cp.base = h.base.WithGroup(name)
	if h.group == "" {
		cp.group = name
	} else {
		cp.group = h.group + "." + name
	}
	return &cp
}

func putAttr(m map[string]any, prefix string, a slog.Attr) {
	if a.Key == "" {
		return
	}
	key := a.Key
	if prefix != "" {
		key = prefix + "." + key
	}
	v := a.Value
	if v.Kind() == slog.KindGroup {
		for _, ga := range v.Group() {
			putAttr(m, key, ga)
		}
		return
	}
	val := v.Any()
	if str, ok := val.(fmt.Stringer); ok {
		val = str.String()
	}
	m[key] = val
}
