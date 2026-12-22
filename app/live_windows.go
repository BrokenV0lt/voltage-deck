//go:build windows

package main

// Live key lights: while OBS is connected, keys that control OBS show whether their thing is on
// (live, recording, muted, scene showing, source visible). Polled with the status timer.

import "sync/atomic"

var (
	keyLive   [NumKeys]KeyLive
	liveBusy  atomic.Bool
	liveShown [2]int // profile and page the lights belong to
)

func (a *App) pollLive() {
	if !a.cfg.Settings.OBSEnabled || !a.obs.Connected() {
		if keyLive != ([NumKeys]KeyLive{}) {
			keyLive = [NumKeys]KeyLive{}
			call(pInvalidateRect, a.hwnd, 0, 0)
			refreshFlyout()
		}
		return
	}
	if !liveBusy.CompareAndSwap(false, true) {
		return
	}
	where := [2]int{a.cfg.ActiveProfile, a.page}
	acts := make([]*Action, NumKeys)
	for i, k := range a.curPage().Keys {
		acts[i] = k.Action.Clone()
	}
	go func() {
		st := a.obs.LiveStates(acts)
		a.later(func() {
			liveBusy.Store(false)
			if where != [2]int{a.cfg.ActiveProfile, a.page} {
				return // page changed meanwhile; the next tick fetches it
			}
			var n [NumKeys]KeyLive
			copy(n[:], st)
			if n != keyLive || liveShown != where {
				keyLive, liveShown = n, where
				call(pInvalidateRect, a.hwnd, 0, 0)
				refreshFlyout()
			}
		})
	}()
}

// liveLight is the key's light for painting (ok=false: no light).
func liveLight(i int) (uintptr, bool) {
	if i < 0 || i >= NumKeys || liveShown != [2]int{app.cfg.ActiveProfile, app.page} {
		return 0, false
	}
	switch keyLive[i] {
	case LiveAlert:
		return cDanger, true
	case LiveOn:
		return cAcc2, true
	}
	return 0, false
}
