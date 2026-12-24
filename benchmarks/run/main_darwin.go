//go:build darwin

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
)

const (
	defaultMediumBytes         = int64(1) << 20
	defaultLargeMB             = 50
	defaultWorkspaceFile       = "internal/app/workbench.go"
	defaultGlideVel            = 480.0  // 8 DIP/frame @ 60 Hz (matches mygo.run/zh/benchmarks)
	defaultFlingVel            = 8000.0 // gui-bench fling profile
	defaultFlingTravel         = 3600.0
	eventsPerFrame             = 4
	defaultTimelineIntervalSec = 1
	defaultTimelineSamples     = 60
)

func moduleRoot() (string, error) {
	gomod := cmdOut("", "go", "env", "GOMOD")
	if gomod == "" || gomod == os.DevNull {
		return os.Getwd()
	}
	return filepath.Dir(gomod), nil
}

func mb(b uint64) float64 { return float64(b) / (1024 * 1024) }

func main() {
	log.SetFlags(log.Ltime)
	log.SetPrefix("bench: ")

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	// Ensure Ctrl+C / SIGTERM terminates any active child MTE process promptly.
	go func() {
		<-ctx.Done()
		log.Printf("interrupted; cleaning up child processes and temporary files...")
		stopAllApps()
	}()

	if err := run(ctx); err != nil {
		stopAllApps()
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		log.Printf("error: %v", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	binFlag := flag.String("bin", "", "existing MTE binary to test (default: build a release binary from current source)")
	probeFlag := flag.String("probe", "", "path to MyGo frames.m probe source (default: auto-detect from go.mod)")
	runs := flag.Int("runs", 5, "number of measured runs per scene")
	idleDur := flag.Duration("idle", 5*time.Second, "settle and idle CPU sampling window")
	scrollDur := flag.Duration("scroll", 5*time.Second, "continuous glide measurement window")
	largeMB := flag.Int("large-mb", defaultLargeMB, "target size of the generated large UTF-8 log file in MiB")
	workspaceFlag := flag.String("workspace", "", "project directory for resident-memory benchmark (default: current repository root)")
	workspaceFileFlag := flag.String("workspace-file", defaultWorkspaceFile, "relative or absolute file to open in the workspace scene (optional)")
	onlyFlag := flag.String("only", "all", "comma-separated scenes: all, startup, workspace, timeline, open, scroll")
	focusFlag := flag.Bool("focus", false, "activate MTE windows to frontmost during runs (default: false, never steals focus)")
	outFlag := flag.String("out", "website/assets/benchmarks.json", "output JSON file path, or - for stdout")
	flag.Parse()

	if *largeMB <= 0 {
		return fmt.Errorf("-large-mb must be positive, got %d", *largeMB)
	}
	if screenLocked() {
		return errors.New("macOS display is locked (loginwindow is active); unlock the screen before running GUI benchmarks")
	}
	noFocus := !*focusFlag

	root, err := moduleRoot()
	if err != nil {
		return err
	}
	scenes := parseSceneFilter(*onlyFlag)

	workspaceDir := *workspaceFlag
	if workspaceDir == "" {
		workspaceDir = root
	} else if !filepath.IsAbs(workspaceDir) {
		workspaceDir = filepath.Join(root, workspaceDir)
	}
	workspaceDir = filepath.Clean(workspaceDir)
	workspaceArgs := []string{workspaceDir}
	workspaceEntryRel := ""
	if *workspaceFileFlag != "" {
		candidate := *workspaceFileFlag
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(workspaceDir, candidate)
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			workspaceArgs = append(workspaceArgs, candidate)
			if rel, err := filepath.Rel(workspaceDir, candidate); err == nil {
				workspaceEntryRel = filepath.ToSlash(rel)
			} else {
				workspaceEntryRel = filepath.Base(candidate)
			}
		}
	}

	workDir, err := os.MkdirTemp("", "mte-bench-*")
	if err != nil {
		return err
	}
	defer func() {
		stopAllApps()
		_ = os.RemoveAll(workDir)
	}()

	// Compile Metal/AppKit + nofocus probe dylib.
	probeSrc := *probeFlag
	if probeSrc == "" {
		probeSrc, err = findMyGoFramesProbe(root)
		if err != nil {
			return err
		}
	}
	dylib := filepath.Join(workDir, "frames.dylib")
	log.Printf("compiling probe from %s", probeSrc)
	if err := compileProbe(probeSrc, dylib); err != nil {
		return fmt.Errorf("compiling probe: %w", err)
	}

	// Resolve or build MTE release binary.
	binPath := *binFlag
	if binPath == "" {
		binPath = filepath.Join(workDir, "mte")
		log.Printf("building MTE release binary")
		if err := buildReleaseBinary(root, binPath); err != nil {
			return fmt.Errorf("building MTE: %w", err)
		}
	} else if !filepath.IsAbs(binPath) {
		binPath = filepath.Join(root, binPath)
	}
	binInfo, err := os.Stat(binPath)
	if err != nil {
		return err
	}

	// Calibrate CPU scale once upfront.
	_, _ = usageOf(os.Getpid())
	refresh, refreshHz := refreshPeriod()

	// Prepare isolated test workspaces for medium (1 MiB) and large (default 50 MiB) log files.
	ws1M := filepath.Join(workDir, "ws1m")
	wsLarge := filepath.Join(workDir, "wslarge")
	if err := os.MkdirAll(ws1M, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(wsLarge, 0o755); err != nil {
		return err
	}

	var file1M, fileLarge string
	var sz1M, szLarge int64
	var lines1M, linesLarge int

	if scenes["open"] {
		file1M = filepath.Join(ws1M, "medium_1m.log")
		sz1M, lines1M, err = generateLogFileToBytes(file1M, defaultMediumBytes)
		if err != nil {
			return err
		}
		log.Printf("generated medium log: %.2f MiB (%d lines)", float64(sz1M)/(1024*1024), lines1M)
	}
	if scenes["open"] || scenes["scroll"] || scenes["timeline"] {
		fileLarge = filepath.Join(wsLarge, fmt.Sprintf("large_%dm.log", *largeMB))
		targetBytes := int64(*largeMB) << 20
		tGen := time.Now()
		szLarge, linesLarge, err = generateLogFileToBytes(fileLarge, targetBytes)
		if err != nil {
			return err
		}
		log.Printf("generated large log: %.2f MiB (%d lines) in %.0fms",
			float64(szLarge)/(1024*1024), linesLarge, float64(time.Since(tGen))/1e6)
	}

	res := &Results{
		SchemaVersion: SchemaVersion,
		Date:          time.Now().UTC().Format(time.RFC3339),
		Commit:        cmdOut(root, "git", "rev-parse", "HEAD"),
		Machine:       machineInfo(refreshHz),
		Versions:      readRepoVersions(root),
		Config: RunConfig{
			Runs:                   *runs,
			IdleSeconds:            idleDur.Seconds(),
			ScrollSeconds:          scrollDur.Seconds(),
			GlideVelocityDipPerSec: defaultGlideVel,
			FlingVelocityDipPerSec: defaultFlingVel,
			WorkspaceName:          filepath.Base(workspaceDir),
			WorkspaceEntryFile:     workspaceEntryRel,
			MediumFileBytes:        sz1M,
			MediumFileLines:        lines1M,
			LargeFileBytes:         szLarge,
			LargeFileLines:         linesLarge,
		},
		Method: defaultMethodNotes(),
		App: AppInfo{
			Name:       "MTE",
			BinarySize: uint64(binInfo.Size()),
		},
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// One unmeasured warmup launch so OS binary/code-sign/dyld caches are warm.
	log.Printf("warmup launch (noFocus=%v)", noFocus)
	if err := warmup(ctx, binPath, dylib, noFocus); err != nil {
		return fmt.Errorf("warmup: %w", err)
	}

	if scenes["startup"] {
		log.Printf("scene: startup & idle (%d runs)", *runs)
		s, err := runStartupScene(ctx, binPath, dylib, *runs, *idleDur, noFocus)
		if err != nil {
			return err
		}
		res.Scenes.Startup = s
	}

	if scenes["workspace"] {
		log.Printf("scene: project workspace resident memory & idle (%s, %d runs)", filepath.Base(workspaceDir), *runs)
		w, err := runWorkspaceScene(ctx, binPath, dylib, workspaceArgs, filepath.Base(workspaceDir), workspaceEntryRel, *runs, *idleDur, noFocus)
		if err != nil {
			return err
		}
		res.Scenes.Workspace = w
	}

	if scenes["timeline"] {
		log.Printf("scene: %ds memory timeline (%ds interval, empty, workspace & %d MiB log)",
			defaultTimelineIntervalSec*defaultTimelineSamples, defaultTimelineIntervalSec, *largeMB)
		tl := &MemoryTimeline{}
		if tl.Empty, err = runMemoryTimeline(ctx, binPath, dylib, "empty", []string{"-n"}, noFocus); err != nil {
			return err
		}
		if tl.Workspace, err = runMemoryTimeline(ctx, binPath, dylib, "workspace", workspaceArgs, noFocus); err != nil {
			return err
		}
		if tl.LargeFile, err = runMemoryTimeline(ctx, binPath, dylib, fmt.Sprintf("%dM.log", *largeMB), []string{fileLarge}, noFocus); err != nil {
			return err
		}
		res.MemoryTimeline = tl
	}

	if scenes["open"] {
		log.Printf("scene: 1 MiB & %d MiB log file open (%d runs)", *largeMB, *runs)
		med, err := runFileOpenScene(ctx, binPath, dylib, "1M", file1M, sz1M, lines1M, *runs, noFocus)
		if err != nil {
			return err
		}
		res.Scenes.MediumFileOpen = med

		large, err := runLargeFileOpenScene(ctx, binPath, dylib, fmt.Sprintf("%dM", *largeMB), fileLarge, szLarge, linesLarge, *runs, noFocus)
		if err != nil {
			return err
		}
		res.Scenes.LargeFileOpen = large
	}

	if scenes["scroll"] {
		log.Printf("scene: %d MiB log file scroll (%d runs)", *largeMB, *runs)
		scrollRes, idleMem, idleCpu, actualHz, err := runLargeFileScrollScene(ctx, binPath, dylib, fileLarge, szLarge, linesLarge, *runs, *idleDur, *scrollDur, refresh, noFocus)
		if err != nil {
			return err
		}
		if actualHz > 0 {
			res.Machine.RefreshHz = actualHz
		}
		res.Scenes.LargeFileScroll = scrollRes
		if res.Scenes.LargeFileOpen != nil {
			res.Scenes.LargeFileOpen.IdleMemory = &idleMem
			res.Scenes.LargeFileOpen.IdleCpuPercent = &idleCpu
		}
	}

	encoded, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	if *outFlag == "" || *outFlag == "-" {
		fmt.Print(string(encoded))
		return nil
	}
	outPath := *outFlag
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(root, outPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, encoded, 0o644); err != nil {
		return err
	}
	log.Printf("wrote %s", outPath)
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func warmup(ctx context.Context, bin, dylib string, noFocus bool) error {
	a, err := launchProbed(bin, dylib, []string{"-n"}, false, noFocus, nil)
	if err != nil {
		return err
	}
	defer a.stop()
	if _, _, err := a.waitWindow(30 * time.Second); err != nil {
		return err
	}
	a.settle(500*time.Millisecond, 10*time.Second)
	return ctx.Err()
}

func runStartupScene(ctx context.Context, bin, dylib string, runs int, idle time.Duration, noFocus bool) (*StartupScene, error) {
	var firstMs, settledMs, peakMem, idleMem, idleCpuMs, idleCpuPct, idleWake, idleFps []float64
	for i := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := launchProbed(bin, dylib, []string{"-n"}, false, noFocus, nil)
		if err != nil {
			return nil, fmt.Errorf("startup run %d: %w", i+1, err)
		}
		_, onScreen, err := a.waitWindow(30 * time.Second)
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("startup run %d waitWindow: %w", i+1, err)
		}
		a.settle(600*time.Millisecond, 15*time.Second)
		ds := a.drawnSnapshot()
		if len(ds) == 0 {
			a.stop()
			return nil, fmt.Errorf("startup run %d: no Metal frames recorded", i+1)
		}
		firstEnd := ds[0].gpuEnd
		settledEnd := ds[len(ds)-1].gpuEnd
		fMs := float64(max(firstEnd, onScreen)-a.started) / 1e6
		sMs := float64(max(settledEnd, onScreen)-a.started) / 1e6

		if !noFocus {
			_ = front(a.pid())
		}
		a.settle(400*time.Millisecond, 5*time.Second)
		if elapsed := time.Duration(nowNs() - max(firstEnd, onScreen)); elapsed < idle {
			if err := sleepCtx(ctx, idle-elapsed); err != nil {
				a.stop()
				return nil, err
			}
		}
		framesBefore := len(a.drawnSnapshot())
		u0, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("startup run %d usage0: %w", i+1, err)
		}
		if err := sleepCtx(ctx, idle); err != nil {
			a.stop()
			return nil, err
		}
		u1, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("startup run %d usage1: %w", i+1, err)
		}
		framesAfter := len(a.drawnSnapshot())

		cpuMsSec := float64(u1.cpu-u0.cpu) / float64(time.Millisecond) / idle.Seconds()
		cpuPct := cpuMsSec / 10.0
		wakeSec := float64(u1.wakeups-u0.wakeups) / idle.Seconds()
		fpsIdle := float64(framesAfter-framesBefore) / idle.Seconds()

		log.Printf("  run %d: firstFrame=%.1fms settled=%.1fms idleMem=%.1fMiB peak=%.1fMiB idleCPU=%.3f%% wakeups=%.1f/s",
			i+1, fMs, sMs, mb(u1.footprint), mb(u1.peak), cpuPct, wakeSec)

		firstMs = append(firstMs, fMs)
		settledMs = append(settledMs, sMs)
		peakMem = append(peakMem, float64(u1.peak))
		idleMem = append(idleMem, float64(u1.footprint))
		idleCpuMs = append(idleCpuMs, cpuMsSec)
		idleCpuPct = append(idleCpuPct, cpuPct)
		idleWake = append(idleWake, wakeSec)
		idleFps = append(idleFps, fpsIdle)
		a.stop()
	}
	return &StartupScene{
		FirstFrameMs:      seriesOf(firstMs),
		SettledFrameMs:    seriesOf(settledMs),
		PeakMemory:        seriesOf(peakMem),
		IdleMemory:        seriesOf(idleMem),
		IdleCpuMsPerSec:   seriesOf(idleCpuMs),
		IdleCpuPercent:    seriesOf(idleCpuPct),
		IdleWakeupsPerSec: seriesOf(idleWake),
		IdleFramesPerSec:  seriesOf(idleFps),
	}, nil
}

func runWorkspaceScene(ctx context.Context, bin, dylib string, args []string, name, entryFile string, runs int, idle time.Duration, noFocus bool) (*WorkspaceScene, error) {
	var firstMs, peakMem, idleMem, idleCpuMs, idleCpuPct, idleWake, idleFps []float64
	for i := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := launchProbed(bin, dylib, args, false, noFocus, nil)
		if err != nil {
			return nil, fmt.Errorf("workspace run %d: %w", i+1, err)
		}
		_, onScreen, err := a.waitWindow(30 * time.Second)
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("workspace run %d waitWindow: %w", i+1, err)
		}
		a.settle(800*time.Millisecond, 15*time.Second)
		ds := a.drawnSnapshot()
		if len(ds) == 0 {
			a.stop()
			return nil, fmt.Errorf("workspace run %d: no Metal frames recorded", i+1)
		}
		firstEnd := ds[0].gpuEnd
		fMs := float64(max(firstEnd, onScreen)-a.started) / 1e6

		if !noFocus {
			_ = front(a.pid())
		}
		// Give workspace file tree + Git scan + Go GC time to settle before measuring resident memory.
		settleTarget := max(idle, 5*time.Second)
		if elapsed := time.Duration(nowNs() - max(firstEnd, onScreen)); elapsed < settleTarget {
			if err := sleepCtx(ctx, settleTarget-elapsed); err != nil {
				a.stop()
				return nil, err
			}
		}
		framesBefore := len(a.drawnSnapshot())
		u0, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("workspace run %d usage0: %w", i+1, err)
		}
		if err := sleepCtx(ctx, idle); err != nil {
			a.stop()
			return nil, err
		}
		u1, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, fmt.Errorf("workspace run %d usage1: %w", i+1, err)
		}
		framesAfter := len(a.drawnSnapshot())

		cpuMsSec := float64(u1.cpu-u0.cpu) / float64(time.Millisecond) / idle.Seconds()
		cpuPct := cpuMsSec / 10.0
		wakeSec := float64(u1.wakeups-u0.wakeups) / idle.Seconds()
		fpsIdle := float64(framesAfter-framesBefore) / idle.Seconds()

		log.Printf("  workspace run %d: firstFrame=%.1fms idleMem=%.1fMiB peak=%.1fMiB idleCPU=%.3f%% wakeups=%.1f/s",
			i+1, fMs, mb(u1.footprint), mb(u1.peak), cpuPct, wakeSec)

		firstMs = append(firstMs, fMs)
		peakMem = append(peakMem, float64(u1.peak))
		idleMem = append(idleMem, float64(u1.footprint))
		idleCpuMs = append(idleCpuMs, cpuMsSec)
		idleCpuPct = append(idleCpuPct, cpuPct)
		idleWake = append(idleWake, wakeSec)
		idleFps = append(idleFps, fpsIdle)
		a.stop()
	}
	return &WorkspaceScene{
		WorkspaceName:     name,
		EntryFile:         entryFile,
		FirstFrameMs:      seriesOf(firstMs),
		PeakMemory:        seriesOf(peakMem),
		IdleMemory:        seriesOf(idleMem),
		IdleCpuMsPerSec:   seriesOf(idleCpuMs),
		IdleCpuPercent:    seriesOf(idleCpuPct),
		IdleWakeupsPerSec: seriesOf(idleWake),
		IdleFramesPerSec:  seriesOf(idleFps),
	}, nil
}

func runMemoryTimeline(ctx context.Context, bin, dylib, label string, args []string, noFocus bool) ([]MemoryPoint, error) {
	a, err := launchProbed(bin, dylib, args, false, noFocus, nil)
	if err != nil {
		return nil, err
	}
	defer a.stop()
	if _, _, err := a.waitWindow(45 * time.Second); err != nil {
		return nil, err
	}
	if !noFocus {
		_ = front(a.pid())
	}
	t0 := time.Now()
	marks := timelineMarks(defaultTimelineIntervalSec, defaultTimelineSamples)
	pts := make([]MemoryPoint, 0, len(marks))
	for _, sec := range marks {
		if err := sleepCtx(ctx, time.Until(t0.Add(time.Duration(sec)*time.Second))); err != nil {
			return nil, err
		}
		u, err := usageOf(a.pid())
		if err != nil {
			return nil, err
		}
		pts = append(pts, MemoryPoint{Sec: sec, Footprint: u.footprint, Peak: u.peak})
		log.Printf("  [%s] t=%2ds footprint=%.1fMiB peak=%.1fMiB", label, sec, mb(u.footprint), mb(u.peak))
	}
	return pts, nil
}

// waitForFileContent waits until the editor viewport ROI finishes rendering a
// newly loaded file, handling large files whose background decode takes longer
// than a short frame quiet window.
func waitForFileContent(ctx context.Context, a *probedApp, large bool) error {
	quiet := 1000 * time.Millisecond
	guard := 30 * time.Second
	if large {
		quiet = 2500 * time.Millisecond
		guard = 90 * time.Second
	}
	deadline := time.Now().Add(guard)
	var firstHash uint64
	sawChange := !large
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !a.alive() {
			return errors.New("app exited while loading file")
		}
		ds := a.drawnSnapshot()
		for _, d := range ds {
			if d.hash == 0 {
				continue
			}
			if firstHash == 0 {
				firstHash = d.hash
			} else if d.hash != firstHash {
				sawChange = true
			}
		}
		if sawChange {
			if a.settle(quiet, 15*time.Second) {
				return nil
			}
		} else {
			// If the file loaded before the very first frame (single hash),
			// allow enough time for background loading before concluding.
			a.mu.Lock()
			last := a.activity
			a.mu.Unlock()
			if last > 0 && nowNs()-last >= uint64(4*time.Second) {
				return nil
			}
		}
		if err := sleepCtx(ctx, 50*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

func runFileOpenScene(ctx context.Context, bin, dylib, label, filePath string, sizeBytes int64, lines, runs int, noFocus bool) (*FileOpenScene, error) {
	editorROI := rect{350, 120, 720, 520}
	large := sizeBytes >= 10<<20
	var coldVis, delta []float64
	for i := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := launchProbed(bin, dylib, []string{filePath}, true, noFocus, &editorROI)
		if err != nil {
			return nil, err
		}
		_, onScreen, err := a.waitWindow(45 * time.Second)
		if err != nil {
			a.stop()
			return nil, err
		}
		if err := waitForFileContent(ctx, a, large); err != nil {
			a.stop()
			return nil, err
		}
		ds := a.drawnSnapshot()
		if len(ds) == 0 {
			a.stop()
			return nil, fmt.Errorf("%s open run %d: no Metal frames recorded", label, i+1)
		}
		finalHash := a.lastHash()
		firstEnd := ds[0].gpuEnd
		var settledEnd uint64
		for _, d := range ds {
			if d.hash != 0 && d.hash == finalHash {
				settledEnd = d.gpuEnd
				break
			}
		}
		if settledEnd == 0 {
			settledEnd = firstEnd
		}
		cMs := float64(max(settledEnd, onScreen)-a.started) / 1e6
		dMs := max(0, float64(settledEnd-firstEnd)/1e6)
		log.Printf("  %s run %d: coldToVisible=%.1fms loadDelta=%.1fms", label, i+1, cMs, dMs)
		coldVis = append(coldVis, cMs)
		delta = append(delta, dMs)
		a.stop()
	}
	return &FileOpenScene{
		FileBytes:       sizeBytes,
		Lines:           lines,
		ColdToVisibleMs: seriesOf(coldVis),
		LoadDeltaMs:     seriesOf(delta),
	}, nil
}

func measureCoreBreakdown(ctx context.Context, filePath string, sizeBytes int64) (CoreBreakdownMs, error) {
	iters := 5
	if sizeBytes >= 64<<20 {
		iters = 3
	}
	var tRead, tHash, tUTF8, tBuf []float64
	for range iters {
		if err := ctx.Err(); err != nil {
			return CoreBreakdownMs{}, err
		}
		runtime.GC()
		t0 := time.Now()
		b, err := os.ReadFile(filePath)
		if err != nil {
			return CoreBreakdownMs{}, err
		}
		t1 := time.Now()
		_ = sha256.Sum256(b)
		t2 := time.Now()
		if !utf8.Valid(b) {
			return CoreBreakdownMs{}, errors.New("generated log file is not valid UTF-8")
		}
		s := string(b)
		b = nil
		t3 := time.Now()
		buf := editor.NewBuffer(s)
		_ = buf.LineCount()
		s = ""
		buf = nil
		t4 := time.Now()
		tRead = append(tRead, float64(t1.Sub(t0))/1e6)
		tHash = append(tHash, float64(t2.Sub(t1))/1e6)
		tUTF8 = append(tUTF8, float64(t3.Sub(t2))/1e6)
		tBuf = append(tBuf, float64(t4.Sub(t3))/1e6)
	}
	runtime.GC()
	bd := CoreBreakdownMs{
		ReadFile:   seriesOf(tRead).Median,
		SHA256:     seriesOf(tHash).Median,
		UTF8Decode: seriesOf(tUTF8).Median,
		NewBuffer:  seriesOf(tBuf).Median,
	}
	bd.Total = bd.ReadFile + bd.SHA256 + bd.UTF8Decode + bd.NewBuffer
	log.Printf("  large core breakdown: read=%.1fms sha256=%.1fms utf8=%.1fms newBuffer=%.1fms total=%.1fms",
		bd.ReadFile, bd.SHA256, bd.UTF8Decode, bd.NewBuffer, bd.Total)
	return bd, nil
}

func runLargeFileOpenScene(ctx context.Context, bin, dylib, label, filePath string, sizeBytes int64, lines, runs int, noFocus bool) (*LargeFileOpenScene, error) {
	bd, err := measureCoreBreakdown(ctx, filePath, sizeBytes)
	if err != nil {
		return nil, err
	}
	base, err := runFileOpenScene(ctx, bin, dylib, label, filePath, sizeBytes, lines, runs, noFocus)
	if err != nil {
		return nil, err
	}
	return &LargeFileOpenScene{
		FileBytes:       base.FileBytes,
		Lines:           base.Lines,
		ColdToVisibleMs: base.ColdToVisibleMs,
		LoadDeltaMs:     base.LoadDeltaMs,
		CoreBreakdownMs: bd,
	}, nil
}

func verifyEditorScroll(ctx context.Context, bin, dylib, filePath string, sizeBytes int64, noFocus bool) (bool, error) {
	editorROI := rect{350, 120, 720, 520}
	a, err := launchProbed(bin, dylib, []string{filePath}, true, noFocus, &editorROI)
	if err != nil {
		return false, err
	}
	defer a.stop()
	if _, _, err := a.waitWindow(45 * time.Second); err != nil {
		return false, err
	}
	if !noFocus {
		_ = front(a.pid())
	}
	if err := waitForFileContent(ctx, a, sizeBytes >= 10<<20); err != nil {
		return false, err
	}
	g, err := a.geometry(5 * time.Second)
	if err != nil {
		return false, err
	}
	if !noFocus {
		a.ensureFocused(true)
	}
	sx, sy := g.w*0.65, g.h*0.55
	p := &poster{a: a}
	p.move(sx, sy)
	if !noFocus {
		p.click(sx, sy)
	}
	a.settle(400*time.Millisecond, 5*time.Second)
	before := a.lastHash()
	p.scroll(sx, sy, 0, phaseBegan, 0)
	every(40, 300*time.Millisecond, func(int) { p.scroll(sx, sy, 12, phaseChanged, 0) })
	p.scroll(sx, sy, 0, phaseEnded, 0)
	a.settle(400*time.Millisecond, 5*time.Second)
	after := a.lastHash()
	ok := before != 0 && after != 0 && before != after
	log.Printf("  scroll verify (pos=%.0f,%.0f size=%.0fx%.0f): before=%x after=%x changed=%v", g.x, g.y, g.w, g.h, before, after, ok)
	return ok, nil
}

func runLargeFileScrollScene(ctx context.Context, bin, dylib, filePath string, sizeBytes int64, lines, runs int, idleDur, scrollDur, defaultRefresh time.Duration, noFocus bool) (*LargeFileScrollScene, Series, Series, float64, error) {
	verified, err := verifyEditorScroll(ctx, bin, dylib, filePath, sizeBytes, noFocus)
	if err != nil {
		return nil, Series{}, Series{}, 0, err
	}
	if !verified {
		return nil, Series{}, Series{}, 0, errors.New("scroll verification failed: editor viewport pixels did not change")
	}

	var idleMems, idleCpus []float64
	var gFps, gCpu, gP50, gP99, gMax, gMissed, gEnd, gPeak []float64
	var fFps, fCpu, fP99, fPeak []float64
	var reportedHz float64

	for i := range runs {
		if err := ctx.Err(); err != nil {
			return nil, Series{}, Series{}, 0, err
		}
		a, err := launchProbed(bin, dylib, []string{filePath}, false, noFocus, nil)
		if err != nil {
			return nil, Series{}, Series{}, 0, err
		}
		if _, _, err := a.waitWindow(45 * time.Second); err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		if !noFocus {
			_ = front(a.pid())
		}
		// Give large file decode + initial paint + GC time to settle before measuring idle and scrolling.
		a.settle(1500*time.Millisecond, 30*time.Second)

		if err := sleepCtx(ctx, idleDur); err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		iu0, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		if err := sleepCtx(ctx, idleDur); err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		iu1, err := usageOf(a.pid())
		if err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		idleCpuPct := (float64(iu1.cpu-iu0.cpu) / float64(time.Millisecond) / idleDur.Seconds()) / 10.0
		idleMems = append(idleMems, float64(iu1.footprint))
		idleCpus = append(idleCpus, idleCpuPct)

		g, err := a.geometry(5 * time.Second)
		if err != nil {
			a.stop()
			return nil, Series{}, Series{}, 0, err
		}
		refresh, hz := refreshPeriodForPoint(g.x+g.w/2, g.y+g.h/2)
		if refresh <= 0 {
			refresh = defaultRefresh
		}
		// macOS ProMotion throttles inactive/non-activating windows to 60 Hz.
		if noFocus && hz > 60 {
			hz = 60
			refresh = time.Second / 60
		}
		if hz > 0 {
			reportedHz = hz
		}
		ratePerSec := int(math.Round(float64(time.Second)/float64(refresh))) * eventsPerFrame
		glideStep := defaultGlideVel / float64(ratePerSec)
		minExpectedGlideFrames := int(scrollDur.Seconds() * float64(time.Second/refresh) * 0.4)
		minExpectedFlingFrames := int(float64(time.Second/refresh) * 0.3)

		sx, sy := g.w*0.65, g.h*0.55
		p := &poster{a: a}

		runGlide := func(forceFront bool) (Pacing, error) {
			if !noFocus {
				a.ensureFocused(forceFront)
				p.move(sx, sy)
				p.click(sx, sy)
			} else {
				p.move(sx, sy)
			}
			if err := sleepCtx(ctx, 200*time.Millisecond); err != nil {
				return Pacing{}, err
			}

			p.scroll(sx, sy, 0, phaseBegan, 0)
			every(ratePerSec, time.Second, func(int) { p.scroll(sx, sy, glideStep, phaseChanged, 0) })

			u0, err := usageOf(a.pid())
			if err != nil {
				return Pacing{}, err
			}
			from := nowNs()
			every(int(math.Round(float64(ratePerSec)*scrollDur.Seconds())), scrollDur, func(int) {
				p.scroll(sx, sy, glideStep, phaseChanged, 0)
			})
			to := nowNs()
			u1, err := usageOf(a.pid())
			if err != nil {
				return Pacing{}, err
			}
			p.scroll(sx, sy, 0, phaseEnded, 0)
			if err := sleepCtx(ctx, 300*time.Millisecond); err != nil {
				return Pacing{}, err
			}

			shown := a.presentedIn(from, to)
			pc := pacingOf(shown, from, to, refresh)
			pc.CpuTotalMs = float64(u1.cpu-u0.cpu) / float64(time.Millisecond)
			if pc.Frames > 0 {
				pc.CpuMsPerFrame = pc.CpuTotalMs / float64(pc.Frames)
			}
			pc.EndMemory = u1.footprint
			pc.PeakMemory = u1.peak
			return pc, nil
		}

		var pc Pacing
		for attempt := range 3 {
			pc, err = runGlide(attempt > 0)
			if err != nil {
				a.stop()
				return nil, Series{}, Series{}, 0, err
			}
			if pc.Frames >= minExpectedGlideFrames {
				break
			}
			log.Printf("  glide run %d attempt %d had only %d frames (window likely occluded), retrying",
				i+1, attempt+1, pc.Frames)
		}
		if pc.Frames < minExpectedGlideFrames {
			a.stop()
			return nil, Series{}, Series{}, 0, fmt.Errorf("glide run %d failed to stay visible (%d frames < %d); make sure the MTE window is not completely covered",
				i+1, pc.Frames, minExpectedGlideFrames)
		}

		log.Printf("  glide run %d (%.0fHz): %d frames (missed=%d) fps=%.2f p99=%.2fms cpu/frame=%.2fms endMem=%.1fMiB peak=%.1fMiB",
			i+1, hz, pc.Frames, pc.Missed, pc.FPS, pc.P99Ms, pc.CpuMsPerFrame, mb(pc.EndMemory), mb(pc.PeakMemory))

		gFps = append(gFps, pc.FPS)
		gCpu = append(gCpu, pc.CpuMsPerFrame)
		gP50 = append(gP50, pc.P50Ms)
		gP99 = append(gP99, pc.P99Ms)
		gMax = append(gMax, pc.MaxMs)
		gMissed = append(gMissed, float64(pc.Missed))
		gEnd = append(gEnd, float64(pc.EndMemory))
		gPeak = append(gPeak, float64(pc.PeakMemory))

		runFling := func(forceFront bool) (Pacing, error) {
			if !noFocus {
				a.ensureFocused(forceFront)
			}
			p.move(sx, sy)
			if err := sleepCtx(ctx, 200*time.Millisecond); err != nil {
				return Pacing{}, err
			}

			dt := 1.0 / float64(ratePerSec)
			tau := defaultFlingTravel / defaultFlingVel
			fu0, err := usageOf(a.pid())
			if err != nil {
				return Pacing{}, err
			}
			fFrom := nowNs()
			p.scroll(sx, sy, 0, phaseBegan, 0)
			every(4, time.Duration(4*dt*float64(time.Second)), func(int) {
				p.scroll(sx, sy, defaultFlingVel*dt, phaseChanged, 0)
			})
			p.scroll(sx, sy, 0, phaseEnded, 0)
			t := 0.0
			every(ratePerSec, time.Second, func(k int) {
				v := defaultFlingVel * math.Exp(-t/tau)
				t += dt
				ph := int64(momentumContinue)
				if k == 0 {
					ph = momentumBegin
				}
				p.scroll(sx, sy, v*dt, 0, ph)
			})
			p.scroll(sx, sy, 0, 0, momentumEnd)
			fTo := nowNs()
			fu1, err := usageOf(a.pid())
			if err != nil {
				return Pacing{}, err
			}
			if err := sleepCtx(ctx, 300*time.Millisecond); err != nil {
				return Pacing{}, err
			}

			fShown := a.presentedIn(fFrom, fTo)
			fpc := pacingOf(fShown, fFrom, fTo, refresh)
			fpc.CpuTotalMs = float64(fu1.cpu-fu0.cpu) / float64(time.Millisecond)
			if fpc.Frames > 0 {
				fpc.CpuMsPerFrame = fpc.CpuTotalMs / float64(fpc.Frames)
			}
			fpc.PeakMemory = fu1.peak
			return fpc, nil
		}

		var fpc Pacing
		for attempt := range 3 {
			fpc, err = runFling(attempt > 0)
			if err != nil {
				a.stop()
				return nil, Series{}, Series{}, 0, err
			}
			if fpc.Frames >= minExpectedFlingFrames {
				break
			}
			log.Printf("  fling run %d attempt %d had only %d frames, retrying", i+1, attempt+1, fpc.Frames)
		}
		if fpc.Frames < minExpectedFlingFrames {
			a.stop()
			return nil, Series{}, Series{}, 0, fmt.Errorf("fling run %d failed to stay visible (%d frames < %d)", i+1, fpc.Frames, minExpectedFlingFrames)
		}

		log.Printf("  fling run %d (%.0fHz): %d frames (missed=%d) fps=%.2f p99=%.2fms cpu/frame=%.2fms peak=%.1fMiB",
			i+1, hz, fpc.Frames, fpc.Missed, fpc.FPS, fpc.P99Ms, fpc.CpuMsPerFrame, mb(fpc.PeakMemory))

		fFps = append(fFps, fpc.FPS)
		fCpu = append(fCpu, fpc.CpuMsPerFrame)
		fP99 = append(fP99, fpc.P99Ms)
		fPeak = append(fPeak, float64(fpc.PeakMemory))

		a.stop()
	}

	scrollRes := &LargeFileScrollScene{
		FileBytes:      sizeBytes,
		Lines:          lines,
		ScrollVerified: verified,
		Glide: ScrollGlideResult{
			FPS:           seriesOf(gFps),
			CpuMsPerFrame: seriesOf(gCpu),
			P50Ms:         seriesOf(gP50),
			P99Ms:         seriesOf(gP99),
			MaxMs:         seriesOf(gMax),
			MissedFrames:  seriesOf(gMissed),
			EndMemory:     seriesOf(gEnd),
			PeakMemory:    seriesOf(gPeak),
		},
		Fling: ScrollFlingResult{
			FPS:           seriesOf(fFps),
			CpuMsPerFrame: seriesOf(fCpu),
			P99Ms:         seriesOf(fP99),
			PeakMemory:    seriesOf(fPeak),
		},
	}
	return scrollRes, seriesOf(idleMems), seriesOf(idleCpus), reportedHz, nil
}
