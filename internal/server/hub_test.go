package server

import "testing"

func TestHubPublishToSubscribers(t *testing.T) {
	h := NewHub()
	a := h.Subscribe()
	b := h.Subscribe()
	h.Publish("changed")
	for name, ch := range map[string]chan string{"a": a, "b": b} {
		select {
		case msg := <-ch:
			if msg != "changed" {
				t.Fatalf("%s got %q", name, msg)
			}
		default:
			t.Fatalf("%s did not receive message", name)
		}
	}
}

func TestHubUnsubscribe(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	h.Unsubscribe(ch)
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after unsubscribe")
	}
	h.Publish("ignored") // 不应 panic
}

func TestHubSlowSubscriberDoesNotBlock(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	for i := 0; i < 10; i++ {
		h.Publish("x")
	}
	if len(ch) > cap(ch) {
		t.Fatal("buffer overflow")
	}
}
