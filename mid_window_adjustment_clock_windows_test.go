package self_mending

import (
	"syscall"
	"time"
	"unsafe"
)

func init() {
	newMAWIAdjustmentClock = func() func() time.Duration {
		kernel := syscall.NewLazyDLL("kernel32.dll")
		counter := kernel.NewProc("QueryPerformanceCounter")
		frequency := kernel.NewProc("QueryPerformanceFrequency")
		var ticksPerSecond int64
		if ok, _, err := frequency.Call(uintptr(unsafe.Pointer(&ticksPerSecond))); ok == 0 {
			panic(err)
		}
		readCounter := func() int64 {
			var ticks int64
			if ok, _, err := counter.Call(uintptr(unsafe.Pointer(&ticks))); ok == 0 {
				panic(err)
			}
			return ticks
		}
		origin := readCounter()
		return func() time.Duration {
			elapsedTicks := readCounter() - origin
			seconds, remainder := elapsedTicks/ticksPerSecond, elapsedTicks%ticksPerSecond
			return time.Duration(seconds)*time.Second + time.Duration(remainder*int64(time.Second)/ticksPerSecond)
		}
	}
}
