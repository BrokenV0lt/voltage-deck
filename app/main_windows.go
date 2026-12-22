//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
)

func main() {
	// If the app ever crashes, keep the reason in crash.txt in the settings folder (shown in Help → diagnostics).
	if d := ConfigDir(); os.MkdirAll(d, 0o755) == nil {
		cp := filepath.Join(d, "crash.txt")
		if st, err := os.Stat(cp); err == nil && st.Size() > 256<<10 {
			os.Remove(cp) // keep it small
		}
		if f, err := os.OpenFile(cp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			debug.SetCrashOutput(f, debug.CrashOptions{})
			f.Close()
		}
	}
	runApp()
}
