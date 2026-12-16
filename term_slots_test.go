package main

import (
	"context"
	"testing"
	"time"
)

// Starting every distro at once froze the app: installs take a slot, two at a time, and the rest wait and say so.
func TestTermTakeSlotCapsAndQueues(t *testing.T) {
	slots := make(chan struct{}, 2)
	r1, _ := termTakeSlot(context.Background(), slots, func() { t.Error("first should not wait") })
	r2, _ := termTakeSlot(context.Background(), slots, func() { t.Error("second should not wait") })
	waited := make(chan struct{}, 1)
	got := make(chan func(), 1)
	go func() {
		r3, err := termTakeSlot(context.Background(), slots, func() { waited <- struct{}{} })
		if err != nil {
			t.Error(err)
		}
		got <- r3
	}()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("third install didn't report it was waiting")
	}
	select {
	case <-got:
		t.Fatal("third install started while two were running")
	case <-time.After(50 * time.Millisecond):
	}
	r1()
	r1() // a second release is a no-op
	select {
	case r3 := <-got:
		r3()
	case <-time.After(2 * time.Second):
		t.Fatal("third install didn't start after one finished")
	}
	r2()
	if len(slots) != 0 {
		t.Fatalf("%d slots still held", len(slots))
	}

	ctx, cancel := context.WithCancel(context.Background())
	slots <- struct{}{}
	slots <- struct{}{}
	cancel()
	if _, err := termTakeSlot(ctx, slots, nil); err == nil {
		t.Fatal("a removed install kept waiting")
	}
}
