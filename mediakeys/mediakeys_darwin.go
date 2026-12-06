//go:build darwin && cgo

package mediakeys

/*
#cgo CFLAGS: -fobjc-arc -mmacosx-version-min=11.0
#cgo LDFLAGS: -framework Cocoa -framework MediaPlayer
#include <stdlib.h>
#include "mediakeys_darwin.h"
*/
import "C"

import (
	"os"
	"runtime"
	"unsafe"
)

// Cocoa wants its run loop on the process's main thread. init runs on the
// main thread, and locking here keeps the main goroutine there until
// RunMain hands that thread to Cocoa.
func init() { runtime.LockOSThread() }

// RunMain runs f on another goroutine and gives the main thread to Cocoa,
// which macOS needs to deliver media keys. It never returns: when f
// returns, the process exits.
func RunMain(f func()) {
	go func() {
		f()
		os.Exit(0)
	}()
	C.mkRun() // never returns
}

func enable(h Handlers) {
	b := func(on bool) C.int {
		if on {
			return 1
		}
		return 0
	}
	C.mkEnable(b(h.Toggle != nil), b(h.Play != nil), b(h.Pause != nil),
		b(h.Next != nil), b(h.Prev != nil), b(h.Seek != nil))
}

func update(st State, _ bool) {
	if st.Title == "" {
		C.mkClear()
		return
	}
	t := C.CString(st.Title)
	defer C.free(unsafe.Pointer(t))
	paused := C.int(0)
	if st.Paused {
		paused = 1
	}
	C.mkUpdate(t, C.double(st.Pos.Seconds()), C.double(st.Len.Seconds()), paused)
}

//export goMediaCommand
func goMediaCommand(cmd C.int) { dispatch(int(cmd)) }

//export goMediaSeek
func goMediaSeek(sec C.double) { dispatchSeek(float64(sec)) }
