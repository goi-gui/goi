package ui

import (
	"runtime/debug"
	"sync/atomic"
)

// heapReclaimMin is how many decoded bytes a page switch must release before
// the runtime is asked to return the freed heap to the OS. A Go GC runs on
// allocation pace, so without this hint a gallery's tens of megabytes stay in
// the process RSS long after their references are gone.
const heapReclaimMin = 4 << 20

// heapReclaimBitmaps is how many lost bitmaps ask for the same reclaim even
// when their pixels are small (a gallery of thumbnails).
const heapReclaimBitmaps = 4

var heapReclaiming atomic.Bool

// reclaimHeap runs the GC and scavenger off the UI goroutine when a release was
// large enough that the saved memory would otherwise sit in the heap. The
// bitmap count catches a page of small thumbnails whose pixel total is under
// the byte threshold but whose fetch/decode garbage is still large.
func (a *App) reclaimHeap(freed, bitmaps int) {
	if (freed < heapReclaimMin && bitmaps < heapReclaimBitmaps) || !heapReclaiming.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer heapReclaiming.Store(false)
		debug.FreeOSMemory()
	}()
}
