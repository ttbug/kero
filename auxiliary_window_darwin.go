//go:build darwin

package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const (
	nsWindowCollectionBehaviorCanJoinAllSpaces    uintptr = 1 << 0
	nsWindowCollectionBehaviorMoveToActiveSpace   uintptr = 1 << 1
	nsWindowCollectionBehaviorFullScreenPrimary   uintptr = 1 << 7
	nsWindowCollectionBehaviorFullScreenAuxiliary uintptr = 1 << 8
	nsWindowCollectionBehaviorFullScreenNone      uintptr = 1 << 9
)

// auxiliaryCollectionBehavior updates an NSWindow's collectionBehavior so it
// never enters full screen itself, moves onto the active Space when shown, and
// can float above a full-screen main window without AppKit child attachment.
func auxiliaryCollectionBehavior(current uintptr) uintptr {
	const clearMask = nsWindowCollectionBehaviorCanJoinAllSpaces |
		nsWindowCollectionBehaviorFullScreenPrimary |
		nsWindowCollectionBehaviorFullScreenNone
	const setMask = nsWindowCollectionBehaviorMoveToActiveSpace |
		nsWindowCollectionBehaviorFullScreenAuxiliary
	return (current &^ clearMask) | setMask
}

func configureAuxiliaryWindow(w *mygo.Window, wantHidden bool) {
	if w == nil {
		return
	}
	mygo.RunOnMain(func() {
		handle := w.NativeHandle()
		if handle == 0 {
			return
		}
		nsWin := objc.ID(handle)
		cur := uintptr(nsWin.Send(objc.RegisterName("collectionBehavior")))
		nsWin.Send(objc.RegisterName("setCollectionBehavior:"), auxiliaryCollectionBehavior(cur))
	})
	if !wantHidden {
		w.Update(func() {
			if !w.IsDestroyed() {
				w.Show()
			}
		})
	}
}
