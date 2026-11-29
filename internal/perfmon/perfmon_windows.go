//go:build windows

package perfmon

import (
	"runtime/pprof"

	"golang.org/x/sys/windows"
)

// threadCreateCount is the OS-thread count the runtime tracks.
func threadCreateCount() int {
	return pprof.Lookup("threadcreate").Count()
}

// processCPUMillis returns THIS process's total CPU time in
// milliseconds via GetProcessTimes (kernel truth, the same anchor
// class the perf package uses for the process start instant).
func processCPUMillis() (float64, string, bool) {
	h := windows.CurrentProcess()
	var create, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &create, &exit, &kernel, &user); err != nil {
		return 0, "GetProcessTimes failed: " + err.Error(), false
	}
	ms := float64(kernel.Nanoseconds()+user.Nanoseconds()) / 1e6
	return ms, "GetProcessTimes (kernel+user)", true
}
