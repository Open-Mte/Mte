//go:build darwin

package main

import (
	"encoding/binary"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	machAbsoluteTime  func() uint64
	machTimebaseInfo  func(info *[2]uint32) int32
	procPidRusage     func(pid, flavor int32, buf unsafe.Pointer) int32
	timebase          [2]uint32
	cpuScale          float64
	cgWindowListCopy  func(option, relativeTo uint32) uintptr
	cfArrayGetCount   func(array uintptr) int
	cfArrayGetValue   func(array uintptr, i int) uintptr
	cfDictGetValue    func(dict, key uintptr) uintptr
	cfNumberGetValue  func(number uintptr, kind int, value unsafe.Pointer) bool
	cfRelease         func(obj uintptr)
	cgRectFromDict    func(dict uintptr, rect *cgRect) bool
	kCGWindowOwnerPID uintptr
	kCGWindowNumber   uintptr
	kCGWindowBounds   uintptr
	kCGWindowLayer    uintptr
	kCGWindowOnScreen uintptr
)

type cgRect struct{ X, Y, W, H float64 }

func sym(lib uintptr, name string) uintptr {
	p, err := purego.Dlsym(lib, name)
	if err != nil {
		panic(err)
	}
	return p
}

func global(lib uintptr, name string) uintptr {
	p := sym(lib, name)
	return **(**uintptr)(unsafe.Pointer(&p))
}

func openLib(path string) uintptr {
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	return lib
}

func init() {
	sys := openLib("/usr/lib/libSystem.B.dylib")
	purego.RegisterLibFunc(&machAbsoluteTime, sys, "mach_absolute_time")
	purego.RegisterLibFunc(&machTimebaseInfo, sys, "mach_timebase_info")
	purego.RegisterLibFunc(&procPidRusage, sys, "proc_pid_rusage")
	machTimebaseInfo(&timebase)

	cf := openLib("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	purego.RegisterLibFunc(&cfArrayGetCount, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&cfArrayGetValue, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&cfDictGetValue, cf, "CFDictionaryGetValue")
	purego.RegisterLibFunc(&cfNumberGetValue, cf, "CFNumberGetValue")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")

	cg := openLib("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	purego.RegisterLibFunc(&cgWindowListCopy, cg, "CGWindowListCopyWindowInfo")
	purego.RegisterLibFunc(&cgRectFromDict, cg, "CGRectMakeWithDictionaryRepresentation")
	kCGWindowOwnerPID = global(cg, "kCGWindowOwnerPID")
	kCGWindowNumber = global(cg, "kCGWindowNumber")
	kCGWindowBounds = global(cg, "kCGWindowBounds")
	kCGWindowLayer = global(cg, "kCGWindowLayer")
	kCGWindowOnScreen = global(cg, "kCGWindowIsOnscreen")
}

func nowNs() uint64 { return machAbsoluteTime() * uint64(timebase[0]) / uint64(timebase[1]) }

type windowInfo struct {
	id       int
	bounds   cgRect
	onScreen bool
}

func windowOf(pid int) (windowInfo, bool) {
	const optionAll, cfNumberSInt64Type = 0, 4
	list := cgWindowListCopy(optionAll, 0)
	if list == 0 {
		return windowInfo{}, false
	}
	defer cfRelease(list)
	num := func(d, key uintptr) int64 {
		var v int64
		if n := cfDictGetValue(d, key); n != 0 {
			cfNumberGetValue(n, cfNumberSInt64Type, unsafe.Pointer(&v))
		}
		return v
	}
	var best windowInfo
	found := false
	for i := range cfArrayGetCount(list) {
		d := cfArrayGetValue(list, i)
		if num(d, kCGWindowOwnerPID) != int64(pid) || num(d, kCGWindowLayer) != 0 {
			continue
		}
		var r cgRect
		if b := cfDictGetValue(d, kCGWindowBounds); b == 0 || !cgRectFromDict(b, &r) {
			continue
		}
		w := windowInfo{id: int(num(d, kCGWindowNumber)), bounds: r, onScreen: num(d, kCGWindowOnScreen) != 0}
		if !found || w.bounds.W*w.bounds.H > best.bounds.W*best.bounds.H {
			best, found = w, true
		}
	}
	return best, found
}

type usage struct {
	cpu             time.Duration
	footprint, peak uint64
	wakeups         uint64
}

func usageOf(pid int) (usage, error) {
	if cpuScale == 0 {
		calibrate()
	}
	var info [512]byte
	if procPidRusage(int32(pid), 4, unsafe.Pointer(&info[0])) != 0 {
		return usage{}, fmt.Errorf("proc_pid_rusage(%d) failed", pid)
	}
	user := binary.LittleEndian.Uint64(info[16:])
	system := binary.LittleEndian.Uint64(info[24:])
	w1 := binary.LittleEndian.Uint64(info[32:])
	w2 := binary.LittleEndian.Uint64(info[40:])
	footprint := binary.LittleEndian.Uint64(info[72:])
	peak := binary.LittleEndian.Uint64(info[240:])
	return usage{
		cpu:       time.Duration(float64(user+system) * cpuScale),
		footprint: footprint,
		peak:      peak,
		wakeups:   w1 + w2,
	}, nil
}

func calibrate() {
	own := func() (uint64, time.Duration) {
		var info [512]byte
		if procPidRusage(int32(syscall.Getpid()), 4, unsafe.Pointer(&info[0])) != 0 {
			panic("proc_pid_rusage self failed")
		}
		user := binary.LittleEndian.Uint64(info[16:])
		system := binary.LittleEndian.Uint64(info[24:])
		var ru syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
			panic(err)
		}
		return user + system, time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	t0, c0 := own()
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); {
	}
	t1, c1 := own()
	cpuScale = float64(c1-c0) / float64(t1-t0)
}

func refreshPeriodForPoint(x, y float64) (time.Duration, float64) {
	script := fmt.Sprintf(`
ObjC.import("AppKit");
var screens = $.NSScreen.screens;
var primaryH = screens.objectAtIndex(0).frame.size.height;
var cx = %g, cy = primaryH - (%g);
var hz = screens.objectAtIndex(0).maximumFramesPerSecond;
for (var i = 0; i < screens.count; i++) {
  var s = screens.objectAtIndex(i);
  var f = s.frame;
  if (cx >= f.origin.x && cx <= f.origin.x + f.size.width && cy >= f.origin.y && cy <= f.origin.y + f.size.height) {
    hz = s.maximumFramesPerSecond;
    break;
  }
}
String(hz);
`, x, y)
	b, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).Output()
	hz := 60.0
	if err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil && v > 0 {
			hz = v
		}
	}
	return time.Duration(float64(time.Second) / hz), hz
}

func refreshPeriod() (time.Duration, float64) {
	b, err := exec.Command("osascript", "-l", "JavaScript", "-e",
		`ObjC.import("AppKit"); String($.NSScreen.mainScreen.maximumFramesPerSecond)`).Output()
	hz := 60.0
	if err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil && v > 0 {
			hz = v
		}
	}
	return time.Duration(float64(time.Second) / hz), hz
}

func screenLocked() bool {
	out := cmdOut("", "osascript", "-l", "JavaScript", "-e",
		`ObjC.import("AppKit"); $.NSWorkspace.sharedWorkspace.frontmostApplication.bundleIdentifier.js`)
	return out == "com.apple.loginwindow" || out == "com.apple.ScreenSaver.Engine"
}

func front(pid int) error {
	script := fmt.Sprintf(`tell application "System Events" to set frontmost of (first process whose unix id is %d) to true`, pid)
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

func cmdOut(dir, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func machineInfo(refreshHz float64) Machine {
	mem, _ := strconv.ParseUint(cmdOut("", "sysctl", "-n", "hw.memsize"), 10, 64)
	display := ""
	for line := range strings.SplitSeq(cmdOut("", "system_profiler", "SPDisplaysDataType"), "\n") {
		if s := strings.TrimSpace(line); strings.HasPrefix(s, "Resolution:") {
			display = strings.TrimSpace(strings.TrimPrefix(s, "Resolution:"))
			break
		}
	}
	return Machine{
		OS:        cmdOut("", "sw_vers", "-productName") + " " + cmdOut("", "sw_vers", "-productVersion"),
		Model:     cmdOut("", "sysctl", "-n", "hw.model"),
		CPU:       cmdOut("", "sysctl", "-n", "machdep.cpu.brand_string"),
		CPUs:      runtime.NumCPU(),
		Memory:    mem,
		Display:   display,
		RefreshHz: refreshHz,
	}
}
