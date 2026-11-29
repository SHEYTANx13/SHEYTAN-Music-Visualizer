//go:build unix

package perfmon

import (
	"bytes"
	"os"
	"runtime/pprof"
	"strconv"
	"syscall"
)

// threadCreateCount is the OS-thread count the runtime tracks (the
// threadcreate profile count — no dumps, no I/O).
func threadCreateCount() int {
	return pprof.Lookup("threadcreate").Count()
}

// processCPUMillis returns THIS process's total CPU time in
// milliseconds. Linux reads /proc/self/stat (utime+stime in clock
// ticks); every other Unix platform reads getrusage(2). The bool is
// false when the platform has no readable source — the reason is
// returned as the second value and shown to the user verbatim.
func processCPUMillis() (float64, string, bool) {
	if raw, err := os.ReadFile("/proc/self/stat"); err == nil {
		if ms, ok := linuxStatCPUMillis(raw); ok {
			return ms, "/proc/self/stat (utime+stime)", true
		}
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		ms := float64(ru.Utime.Sec+ru.Stime.Sec)*1000.0 +
			float64(ru.Utime.Usec+ru.Stime.Usec)/1000.0
		return ms, "getrusage(RUSAGE_SELF)", true
	}
	return 0, "no readable process CPU-time source on this platform", false
}

// linuxStatCPUMillis parses utime+stime (fields 14+15, 1-based) from
// one /proc/<pid>/stat line. The comm field may contain spaces and
// parentheses, so parsing starts AFTER the last ')'.
func linuxStatCPUMillis(raw []byte) (float64, bool) {
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 || i+2 >= len(raw) {
		return 0, false
	}
	fields := bytes.Fields(raw[i+2:])
	// After the trailing ')' the remaining fields start at state
	// (field 3), so utime (14) and stime (15) are indexes 11 and 12.
	if len(fields) < 13 {
		return 0, false
	}
	utime, err1 := strconv.ParseFloat(string(fields[11]), 64)
	stime, err2 := strconv.ParseFloat(string(fields[12]), 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	ticks := utime + stime
	return ticks * (1000.0 / 100.0), true // CLK_TCK is fixed at 100 on Linux
}
