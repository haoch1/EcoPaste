package app

import (
	"context"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/native"
)

func TestCaptureWhileSavingSlowImage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	q := newCaptureQueue()
	saving, release := make(chan struct{}), make(chan struct{})
	saved := make(chan uint32, 3)
	done := make(chan struct{})
	go func() {
		defer close(done)
		q.run(ctx, func(task captureTask) {
			if task.raw.Sequence == 1 {
				close(saving)
				// Hold the first write open while the reader receives two more changes.
				select {
				case <-release:
				case <-ctx.Done():
					return
				}
			}
			saved <- task.raw.Sequence
		})
	}()
	push := func(seq uint32) {
		t.Helper()
		if !q.push(ctx, captureTask{raw: native.CaptureBuffer{Sequence: seq}}) {
			t.Fatal("reader blocked by storage")
		}
	}
	push(1)
	select {
	case <-saving:
	case <-ctx.Done():
		t.Fatal("worker did not start")
	}
	push(2)
	push(3)
	close(release)
	for want := uint32(1); want <= 3; want++ {
		select {
		case got := <-saved:
			if got != want {
				t.Fatalf("saved %d before %d", got, want)
			}
		case <-ctx.Done():
			t.Fatal("capture lost")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
	if !q.space.TryAcquire(queueBytes) {
		t.Fatal("queue did not release capacity")
	}
}

func TestCaptureQueueCancellation(t *testing.T) {
	for _, limit := range []string{"bytes", "count"} {
		t.Run(limit, func(t *testing.T) {
			q := newCaptureQueue()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if limit == "bytes" {
				if !q.space.TryAcquire(queueBytes) {
					t.Fatal("reserve")
				}
			} else {
				for range cap(q.tasks) {
					q.tasks <- captureTask{}
				}
			}
			result := make(chan bool, 1)
			go func() { result <- q.push(ctx, captureTask{}) }()
			cancel()
			select {
			case ok := <-result:
				if ok {
					t.Fatal("enqueued after cancellation")
				}
			case <-time.After(time.Second):
				t.Fatal("blocked after cancellation")
			}
		})
	}
}
