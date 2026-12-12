package app

import (
	"context"
	"errors"
	"time"

	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
	"golang.org/x/sync/semaphore"
)

// Keep both the number and the total size of waiting buffers bounded.
// A single oversized item may occupy the whole queue. This is backpressure,
// independent of the user's configured per-item capture limits.
const queueBytes = 32 << 20

type captureTask struct {
	raw    native.CaptureBuffer
	cfg    settings.Clipboard
	manual bool
	err    error
}

func (t *captureTask) weight() int64 {
	return int64(min(queueBytes, max(1, t.raw.Bytes())))
}

type captureQueue struct {
	tasks chan captureTask
	space *semaphore.Weighted
}

func newCaptureQueue() *captureQueue {
	return &captureQueue{tasks: make(chan captureTask, 16), space: semaphore.NewWeighted(queueBytes)}
}

func (q *captureQueue) push(ctx context.Context, task captureTask) bool {
	weight := task.weight()
	if q.space.Acquire(ctx, weight) != nil {
		return false
	}
	select {
	case <-ctx.Done():
		q.space.Release(weight)
		return false
	case q.tasks <- task:
		return true
	}
}

// One consumer preserves capture order, even if a large image needs a
// costly DIB conversion. The reader can already copy the next notification.
func (q *captureQueue) run(ctx context.Context, save func(captureTask)) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case task := <-q.tasks:
			q.space.Release(task.weight())
			save(task)
		}
	}
}

func (a *Application) captureNow() {
	select {
	case a.manualCapture <- struct{}{}:
	default:
	}
}

func (a *Application) monitor(cx *core.Scope) {
	changed := make(chan struct{}, 1)
	a.jobs.Go(func() {
		if err := native.Listen(a.ctx, changed); err != nil {
			cx.Post(func() {
				native.Dialog(tr("剪贴板监听启动失败，请退出后重试。", "Could not monitor the clipboard. Restart EcoPaste."))
			})
		}
	})
	q := newCaptureQueue()
	a.jobs.Go(func() { q.run(a.ctx, a.saveCapture) })
	a.jobs.Go(func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		var last uint32
		for {
			manual := false
			select {
			case <-a.ctx.Done():
				return
			case t := <-tick.C:
				cx.Post(func() {
					if a.window.Visible() {
						a.panel.clock.Set(t)
					}
					a.cleanup()
				})
				continue
			case <-a.manualCapture:
				manual = true
			case <-changed:
				if seq := native.Sequence(); a.paused.Load() || (seq != 0 && seq == last) {
					continue
				}
			}
			task := a.readCapture(manual)
			seq := task.raw.Sequence
			if !manual && (a.paused.Load() || (seq != 0 && seq == last)) {
				continue
			}
			if task.err == nil {
				last = seq
				if !manual && task.raw.Bytes() == 0 {
					continue
				}
			}
			if !q.push(a.ctx, task) {
				return
			}
		}
	})
}

func (a *Application) readCapture(manual bool) captureTask {
	task := captureTask{manual: manual, cfg: a.preferences.Snapshot().Clipboard}
	order := task.cfg.Capture.Order
	task.raw, task.err = native.ReadClipboard(order, a.store.SourceApps)
	if errors.Is(task.err, native.ErrBusy) {
		select {
		case <-a.ctx.Done():
			return task
		case <-time.After(50 * time.Millisecond):
		}
		task.raw, task.err = native.ReadClipboard(order, a.store.SourceApps)
	}
	return task
}

func (a *Application) saveCapture(task captureTask) {
	if a.ctx.Err() != nil || (!task.manual && a.paused.Load()) {
		return
	}
	saved, err := false, task.err
	if err == nil {
		data, source, decodeErr := task.raw.Decode()
		err = decodeErr
		if err == nil && (task.manual || !a.paused.Load()) {
			saved, err = a.store.CaptureWith(a.ctx, data, source, task.cfg)
		}
	}
	manual, limited := task.manual, task.cfg.History.MaxCount > 0
	if a.ctx.Err() != nil || (!saved && err == nil && !manual) {
		return
	}
	a.scope.Post(func() {
		if saved {
			if !manual && a.window.Visible() {
				a.panel.reload(true)
			}
			if limited {
				a.cleanup()
			}
		}
		if manual {
			a.show()
		}
		if err != nil {
			a.panel.notice(friendly(err))
		}
	})
}
