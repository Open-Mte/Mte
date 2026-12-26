package app

import (
	"os"
	"runtime/debug"
	"sync"
	"time"

	"mte/internal/textfile"
)

const (
	// defaultGCPercent lowers Go's default heap growth headroom (100% -> 60%)
	// for desktop GUI workloads, trimming resident and peak memory without
	// overriding an explicit GOGC environment variable.
	defaultGCPercent = 60

	// reclaimMinBytes avoids triggering OS memory reclamation for small edits
	// or tiny tabs, focusing on large files, large images, diffs, and workspace drops.
	reclaimMinBytes int64 = 4 << 20

	// reclaimDelay coalesces burst releases (e.g. Close Others or workspace switch)
	// before invoking background reclamation off the UI thread.
	reclaimDelay = 400 * time.Millisecond

	// reclaimCooldown rate-limits FreeOSMemory runs under rapid user actions.
	reclaimCooldown = 5 * time.Second
)

// configureGC applies MTE's default GOGC target unless the user or harness
// explicitly configured GOGC in the environment. It returns the previous GOGC
// value and whether a change was applied.
func configureGC() (prev int, applied bool) {
	if os.Getenv("GOGC") != "" {
		return 0, false
	}
	return debug.SetGCPercent(defaultGCPercent), true
}

// memoryReclaimer schedules debounced, cooldown-throttled background OS memory
// reclamation (debug.FreeOSMemory) after high-watermark memory events.
type memoryReclaimer struct {
	delay    time.Duration
	cooldown time.Duration
	reclaim  func()

	mu      sync.Mutex
	timer   *time.Timer
	lastRun time.Time
	running bool
	pending bool
	stopped bool
}

func newMemoryReclaimer(delay, cooldown time.Duration, reclaim func()) *memoryReclaimer {
	if reclaim == nil {
		reclaim = debug.FreeOSMemory
	}
	return &memoryReclaimer{
		delay:    delay,
		cooldown: cooldown,
		reclaim:  reclaim,
	}
}

func newDefaultMemoryReclaimer() *memoryReclaimer {
	return newMemoryReclaimer(reclaimDelay, reclaimCooldown, debug.FreeOSMemory)
}

// Schedule requests a background memory reclaim if releasedBytes meets or
// exceeds reclaimMinBytes. Multiple calls within the debounce window coalesce
// into a single reclamation pass.
func (r *memoryReclaimer) Schedule(releasedBytes int64) {
	if r == nil || releasedBytes < reclaimMinBytes {
		return
	}
	r.ScheduleForced()
}

// ScheduleForced requests a debounced, cooldown-throttled background memory
// reclaim regardless of a single document's byte count (e.g. workspace switch
// or window close).
func (r *memoryReclaimer) ScheduleForced() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return
	}
	if r.running {
		r.pending = true
		return
	}
	wait := r.delay
	if !r.lastRun.IsZero() {
		if rem := time.Until(r.lastRun.Add(r.cooldown)); rem > wait {
			wait = rem
		}
	}
	if r.timer != nil {
		r.timer.Reset(wait)
		return
	}
	r.timer = time.AfterFunc(wait, r.run)
}

// ScheduleAfterFileLoad waits in the background for a large file's async
// SHA-256 digest (which holds the initial raw string) to finish, then schedules
// a coalesced memory reclaim so temporary load buffers return to the OS promptly.
func (r *memoryReclaimer) ScheduleAfterFileLoad(f *textfile.File, bytes int64) {
	if r == nil || bytes < reclaimMinBytes {
		return
	}
	if f == nil {
		r.Schedule(bytes)
		return
	}
	go func() {
		f.WaitDigest()
		r.Schedule(bytes)
	}()
}

func (r *memoryReclaimer) run() {
	r.mu.Lock()
	if r.stopped || r.running {
		r.mu.Unlock()
		return
	}
	r.timer = nil
	r.running = true
	r.pending = false
	fn := r.reclaim
	r.mu.Unlock()

	if fn != nil {
		fn()
	}

	r.mu.Lock()
	r.running = false
	r.lastRun = time.Now()
	reschedule := r.pending && !r.stopped
	r.pending = false
	if reschedule {
		wait := max(r.delay, r.cooldown)
		r.timer = time.AfterFunc(wait, r.run)
	}
	r.mu.Unlock()
}

// Stop cancels any pending reclaim timer and prevents future schedules.
func (r *memoryReclaimer) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	r.pending = false
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func docMemoryBytes(d *document) int64 {
	if d == nil {
		return 0
	}
	var total int64
	if d.textModel != nil && d.buffer != nil {
		total += int64(d.buffer.Len())
	}
	if d.diff != nil {
		if d.diff.Old != nil {
			total += int64(d.diff.Old.Len())
		}
		if d.diff.New != nil {
			total += int64(d.diff.New.Len())
		}
	}
	if d.image != nil {
		raw := int64(d.image.size)
		if d.image.width > 0 && d.image.height > 0 {
			pixels := int64(d.image.width) * int64(d.image.height) * 4
			if pixels > raw {
				raw = pixels
			}
		}
		total += raw
	}
	return total
}

func (a *app) memoryReclaimer() *memoryReclaimer {
	if a == nil {
		return nil
	}
	if a.reclaimer != nil {
		return a.reclaimer
	}
	if a.manager != nil {
		return a.manager.reclaimer
	}
	return nil
}

func (a *app) reclaimMemory(releasedBytes int64) {
	a.memoryReclaimer().Schedule(releasedBytes)
}

func (a *app) reclaimWorkspaceMemory() {
	a.memoryReclaimer().ScheduleForced()
}

func (a *app) reclaimAfterFileLoad(f *textfile.File, bytes int64) {
	a.memoryReclaimer().ScheduleAfterFileLoad(f, bytes)
}
