package logbuf

import (
	"testing"
	"time"
)

func TestBufferSubscribeFromResumes(t *testing.T) {
	b := New(10)
	b.Append(Entry{Time: time.Now(), Level: "INFO", Message: "one"})
	b.Append(Entry{Time: time.Now(), Level: "INFO", Message: "two"})
	ch, replay, cancel := b.SubscribeFrom(1)
	defer cancel()
	if len(replay) != 1 || replay[0].Seq != 2 || replay[0].Message != "two" {
		t.Fatalf("replay = %+v", replay)
	}
	b.Append(Entry{Time: time.Now(), Level: "INFO", Message: "three"})
	select {
	case e := <-ch:
		if e.Seq != 3 || e.Message != "three" {
			t.Fatalf("live = %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("missing live entry")
	}
}
