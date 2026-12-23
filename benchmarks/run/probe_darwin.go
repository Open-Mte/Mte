//go:build darwin

package main

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed probe/nofocus.m
var noFocusProbeSrc []byte

type drawn struct{ seq, commit, gpuEnd, tick, hash, arrived uint64 }
type presented struct{ seq, at uint64 }
type rect struct{ X, Y, W, H float64 }
type geometry struct {
	window     int
	w, h, x, y float64
	fw, fh     float64
}

type probedApp struct {
	cmd      *exec.Cmd
	started  uint64
	ctl      *os.File
	exited   chan struct{}
	stopOnce sync.Once
	tempHome string
	tempRun  string

	mu       sync.Mutex
	drawns   []drawn
	shown    map[uint64]uint64
	shows    []presented
	scrollEv int
	activity uint64
	roiSince uint64
	geom     *geometry
	geomSeq  int
	keySeq   int
	key      bool
	contentH float64
}

var (
	activeMu   sync.Mutex
	activeApps = map[*probedApp]struct{}{}
)

func registerApp(a *probedApp) {
	activeMu.Lock()
	activeApps[a] = struct{}{}
	activeMu.Unlock()
}

func unregisterApp(a *probedApp) {
	activeMu.Lock()
	delete(activeApps, a)
	activeMu.Unlock()
}

// stopAllApps terminates every active benchmark child process and deletes its
// isolated HOME and XDG_RUNTIME_DIR directories (used on error or Ctrl+C).
func stopAllApps() {
	activeMu.Lock()
	apps := make([]*probedApp, 0, len(activeApps))
	for a := range activeApps {
		apps = append(apps, a)
	}
	activeMu.Unlock()
	for _, a := range apps {
		a.stop()
	}
}

func findMyGoFramesProbe(repoRoot string) (string, error) {
	dir := cmdOut(repoRoot, "go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo")
	if dir == "" {
		return "", errors.New("could not locate github.com/egoist/mygo module directory")
	}
	p := filepath.Join(dir, "benchmarks", "dashboard", "frames", "frames.m")
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("frames.m not found at %s: %w", p, err)
	}
	return p, nil
}

func compileProbe(src, out string) error {
	nfPath := filepath.Join(filepath.Dir(out), "nofocus.m")
	if err := os.WriteFile(nfPath, noFocusProbeSrc, 0o600); err != nil {
		return err
	}
	cmd := exec.Command("clang", "-O2", "-dynamiclib", "-fno-objc-arc",
		"-framework", "Foundation", "-framework", "Metal", "-framework", "QuartzCore", "-framework", "AppKit",
		src, nfPath, "-o", out)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func buildReleaseBinary(repoRoot, out string) error {
	cmd := exec.Command("go", "build", "-trimpath", "-tags", "mygo_noinspector",
		"-ldflags", "-s -w -X github.com/egoist/mygo.production=1", "-o", out, ".")
	cmd.Dir = repoRoot
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func launchProbed(bin, dylib string, args []string, readback, noFocus bool, roi *rect) (*probedApp, error) {
	tempHome, err := os.MkdirTemp("/tmp", "mtebh-")
	if err != nil {
		return nil, err
	}
	tempRun, err := os.MkdirTemp("/tmp", "mtebr-")
	if err != nil {
		os.RemoveAll(tempHome)
		return nil, err
	}
	os.Chmod(tempRun, 0o700)
	os.MkdirAll(filepath.Join(tempHome, "Library", "Application Support", "MTE"), 0o700)
	os.MkdirAll(filepath.Join(tempHome, "Library", "Caches"), 0o700)
	os.MkdirAll(filepath.Join(tempHome, "Library", "Preferences"), 0o700)

	framesR, framesW, err := os.Pipe()
	if err != nil {
		os.RemoveAll(tempHome)
		os.RemoveAll(tempRun)
		return nil, err
	}
	ctlR, ctlW, err := os.Pipe()
	if err != nil {
		framesR.Close()
		framesW.Close()
		os.RemoveAll(tempHome)
		os.RemoveAll(tempRun)
		return nil, err
	}

	fullArgs := slices.Clone(args)
	cmd := exec.Command(bin, fullArgs...)
	env := make([]string, 0, len(os.Environ())+8)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "XDG_RUNTIME_DIR=") || strings.HasPrefix(kv, "DYLD_INSERT_LIBRARIES=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"HOME="+tempHome,
		"XDG_RUNTIME_DIR="+tempRun,
		"DYLD_INSERT_LIBRARIES="+dylib,
		"BENCH_FRAMES_FD=3",
		"BENCH_CTL_FD=4",
	)
	if readback {
		env = append(env, "BENCH_READBACK=1")
	}
	if noFocus {
		env = append(env, "BENCH_NO_FOCUS=1")
	}
	if os.Getenv("BENCH_DEBUG") != "" {
		env = append(env, "BENCH_DEBUG=1")
	}
	cmd.Env = env
	cmd.ExtraFiles = []*os.File{framesW, ctlR}
	if os.Getenv("BENCH_DEBUG") != "" {
		cmd.Stderr = os.Stderr
	}

	a := &probedApp{
		cmd:      cmd,
		ctl:      ctlW,
		exited:   make(chan struct{}),
		tempHome: tempHome,
		tempRun:  tempRun,
		shown:    map[uint64]uint64{},
	}
	if roi != nil {
		a.setROI(*roi)
	}
	a.started = nowNs()
	if err := cmd.Start(); err != nil {
		framesR.Close()
		framesW.Close()
		ctlR.Close()
		ctlW.Close()
		os.RemoveAll(tempHome)
		os.RemoveAll(tempRun)
		return nil, err
	}
	framesW.Close()
	ctlR.Close()
	registerApp(a)
	go a.read(framesR)
	go func() {
		cmd.Wait()
		close(a.exited)
	}()
	return a, nil
}

func (a *probedApp) read(f *os.File) {
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		t := nowNs()
		fs := strings.Fields(s.Text())
		if len(fs) == 0 {
			continue
		}
		n := make([]uint64, len(fs))
		for i := 1; i < len(fs); i++ {
			n[i], _ = strconv.ParseUint(fs[i], 10, 64)
		}
		a.mu.Lock()
		switch fs[0] {
		case "C":
			if len(n) >= 6 {
				a.drawns = append(a.drawns, drawn{n[1], n[2], n[3], n[4], n[5], t})
				a.activity = t
			}
		case "P":
			a.activity = t
		case "S":
			if len(n) >= 3 {
				if _, seen := a.shown[n[1]]; !seen || a.shown[n[1]] == 0 {
					if !seen {
						a.shows = append(a.shows, presented{n[1], n[2]})
					} else if n[2] != 0 {
						for i := range a.shows {
							if a.shows[i].seq == n[1] {
								a.shows[i].at = n[2]
							}
						}
					}
					a.shown[n[1]] = n[2]
				}
			}
		case "E":
			if len(n) >= 2 && n[1] == 22 { // NSEventTypeScrollWheel = 22
				a.scrollEv++
			}
		case "G":
			if len(fs) >= 8 {
				f := make([]float64, 8)
				for i := 1; i < 8; i++ {
					f[i], _ = strconv.ParseFloat(fs[i], 64)
				}
				a.geom = &geometry{int(f[1]), f[2], f[3], f[4], f[5], f[6], f[7]}
				a.geomSeq++
			}
		case "N":
			if os.Getenv("BENCH_DEBUG") != "" {
				fmt.Fprintln(os.Stderr, "[probe]", s.Text())
			}
		case "K":
			if len(n) >= 3 {
				a.key = n[1] == 1 && n[2] == 1
				a.keySeq++
			}
		}
		a.mu.Unlock()
	}
}

func (a *probedApp) pid() int { return a.cmd.Process.Pid }

func (a *probedApp) alive() bool {
	select {
	case <-a.exited:
		return false
	default:
		return true
	}
}

func (a *probedApp) stop() {
	a.stopOnce.Do(func() {
		unregisterApp(a)
		if a.cmd != nil && a.cmd.Process != nil {
			_ = a.cmd.Process.Kill()
		}
		<-a.exited
		_ = a.ctl.Close()
		_ = os.RemoveAll(a.tempHome)
		_ = os.RemoveAll(a.tempRun)
	})
}

func (a *probedApp) setROI(r rect) {
	line := "off\n"
	a.mu.Lock()
	h := a.contentH
	a.mu.Unlock()
	if r.W > 0 {
		if h > 0 {
			r.H = min(r.H, h-r.Y)
		}
		line = fmt.Sprintf("roi %g %g %g %g %g\n", r.X, r.Y, r.W, r.H, h)
	}
	_, _ = a.ctl.WriteString(line)
	a.mu.Lock()
	a.roiSince = nowNs()
	a.mu.Unlock()
}

func (a *probedApp) waitWindow(guard time.Duration) (windowInfo, uint64, error) {
	end := time.Now().Add(guard)
	for time.Now().Before(end) {
		if !a.alive() {
			return windowInfo{}, 0, errors.New("app exited before showing window")
		}
		if w, ok := windowOf(a.pid()); ok && w.onScreen && w.bounds.W > 100 {
			return w, nowNs(), nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return windowInfo{}, 0, errors.New("no window came on screen")
}

func (a *probedApp) settle(quiet, guard time.Duration) bool {
	start := nowNs()
	end := start + uint64(guard)
	for {
		a.mu.Lock()
		last := max(a.activity, start)
		a.mu.Unlock()
		t := nowNs()
		if t-last >= uint64(quiet) && t > last {
			return true
		}
		if t > end || !a.alive() {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (a *probedApp) geometry(guard time.Duration) (geometry, error) {
	a.mu.Lock()
	seq := a.geomSeq
	a.mu.Unlock()
	_, _ = a.ctl.WriteString("geom\n")
	end := nowNs() + uint64(guard)
	for {
		a.mu.Lock()
		g := a.geom
		done := a.geomSeq > seq
		if done && g.window != 0 {
			a.contentH = g.h
		}
		a.mu.Unlock()
		if done {
			if g.window == 0 {
				return geometry{}, errors.New("probe found no window")
			}
			return *g, nil
		}
		if nowNs() > end || !a.alive() {
			return geometry{}, errors.New("probe did not tell geometry")
		}
		time.Sleep(time.Millisecond)
	}
}

func (a *probedApp) askKey(cmd string) bool {
	a.mu.Lock()
	seq := a.keySeq
	a.mu.Unlock()
	_, _ = a.ctl.WriteString(cmd + "\n")
	end := nowNs() + uint64(2*time.Second)
	for nowNs() < end && a.alive() {
		a.mu.Lock()
		done, key := a.keySeq > seq, a.key
		a.mu.Unlock()
		if done {
			return key
		}
		time.Sleep(200 * time.Microsecond)
	}
	return false
}

func (a *probedApp) ensureFocused(force bool) bool {
	for i := range 3 {
		if !force && i == 0 && a.askKey("key?") {
			return true
		}
		_ = front(a.pid())
		if a.askKey("front") {
			time.Sleep(100 * time.Millisecond)
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return a.askKey("key?")
}

func (a *probedApp) drawnSnapshot() []drawn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.drawns)
}

func (a *probedApp) presentedIn(from, to uint64) []uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []uint64
	for _, s := range a.shows {
		if s.at >= from && s.at <= to {
			out = append(out, s.at)
		}
	}
	return out
}

func (a *probedApp) lastHash() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := len(a.drawns) - 1; i >= 0; i-- {
		d := a.drawns[i]
		if d.commit < a.roiSince {
			break
		}
		if d.hash != 0 {
			return d.hash
		}
	}
	return 0
}

const (
	phaseBegan       = 1
	phaseChanged     = 2
	phaseEnded       = 4
	momentumBegin    = 1
	momentumContinue = 2
	momentumEnd      = 3
)

type poster struct {
	a    *probedApp
	next int
}

func (p *poster) send(format string, args ...any) {
	p.next++
	_, _ = fmt.Fprintf(p.a.ctl, format+"\n", append([]any{p.next}, args...)...)
}
func (p *poster) move(x, y float64)  { p.send("move %d %g %g", x, y) }
func (p *poster) click(x, y float64) { p.send("click %d %g %g", x, y) }
func (p *poster) scroll(x, y, dy float64, phase, momentum int64) {
	p.send("scroll %d %g %g %g %d %d", x, y, dy, phase, momentum)
}

func every(n int, d time.Duration, f func(i int)) {
	start := time.Now()
	for i := range n {
		if wait := time.Until(start.Add(d * time.Duration(i) / time.Duration(n))); wait > 0 {
			time.Sleep(wait)
		}
		f(i)
	}
}
