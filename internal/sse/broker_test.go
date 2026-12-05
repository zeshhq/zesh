package sse

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBroker_PublishSubscribeAndIsolate(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	execA := uuid.New()
	execB := uuid.New()

	chA1, unsubA1 := b.Subscribe(execA)
	defer unsubA1()
	chA2, unsubA2 := b.Subscribe(execA)
	defer unsubA2()
	chB, unsubB := b.Subscribe(execB)
	defer unsubB()

	if got := b.SubscriberCount(execA); got != 2 {
		t.Fatalf("expected 2 subscribers for execA, got %d", got)
	}

	b.Publish(Event{
		ExecutionID: execA,
		Type:        "step.started",
		StepID:      "create_box",
	})

	for _, ch := range []<-chan Event{chA1, chA2} {
		select {
		case ev := <-ch:
			if ev.Type != "step.started" || ev.StepID != "create_box" || ev.ID == "" {
				t.Fatalf("unexpected event payload: %+v", ev)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for event on subscriber channel")
		}
	}

	select {
	case ev := <-chB:
		t.Fatalf("execB subscriber should not receive execA event: %+v", ev)
	case <-time.After(25 * time.Millisecond):
	}
}

func TestBroker_UnsubscribeIsIdempotentAndClosesChannel(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	execID := uuid.New()
	ch, unsub := b.Subscribe(execID)

	unsub()
	unsub()

	if got := b.SubscriberCount(execID); got != 0 {
		t.Fatalf("expected 0 subscribers after unsubscribe, got %d", got)
	}

	if _, ok := <-ch; ok {
		t.Fatal("expected subscriber channel to be closed after unsubscribe")
	}
}

func TestBroker_SlowSubscriberDoesNotBlockPublish(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	execID := uuid.New()
	_, unsub := b.Subscribe(execID)
	defer unsub()

	done := make(chan struct{})
	go func() {
		for i := 0; i < defaultSubscriberBuffer*2; i++ {
			b.Publish(Event{
				ExecutionID: execID,
				Type:        "agent.thought",
			})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on slow subscriber")
	}
}

func TestBroker_ConcurrentPublishAndUnsubscribe(t *testing.T) {
	b := NewBroker()
	execID := uuid.New()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ch, unsub := b.Subscribe(execID)
			go func() {
				for range ch {
				}
			}()
			b.Publish(Event{ExecutionID: execID, Type: "agent.thought"})
			unsub()
		}()
	}

	wg.Wait()
	b.Close()
}
