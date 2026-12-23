// Command run executes MTE's native desktop performance benchmarks on macOS
// and writes a stable, chart-friendly JSON report modeled after MyGo's
// benchmarks/results.json format.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SchemaVersion identifies the JSON output contract for chart consumers.
const SchemaVersion = 1

// Results is the top-level benchmark output written to JSON.
type Results struct {
	SchemaVersion  int             `json:"schemaVersion"`
	Date           string          `json:"date"`
	Commit         string          `json:"commit"`
	Machine        Machine         `json:"machine"`
	Versions       Versions        `json:"versions"`
	Config         RunConfig       `json:"config"`
	Method         MethodNotes     `json:"method"`
	App            AppInfo         `json:"app"`
	Scenes         Scenes          `json:"scenes"`
	MemoryTimeline *MemoryTimeline `json:"memoryTimeline,omitempty"`
}

// Machine describes the hardware and display where the run took place.
type Machine struct {
	OS        string  `json:"os"`
	Model     string  `json:"model"`
	CPU       string  `json:"cpu"`
	CPUs      int     `json:"cpus"`
	Memory    uint64  `json:"memory"`
	Display   string  `json:"display"`
	RefreshHz float64 `json:"refreshHz"`
}

// Versions pins the MTE, Go, and MyGo versions recorded in the repo.
type Versions struct {
	MTE  string `json:"mte"`
	Go   string `json:"go"`
	MyGo string `json:"mygo"`
}

// RunConfig records the benchmark parameters used to produce this file.
type RunConfig struct {
	Runs                   int     `json:"runs"`
	IdleSeconds            float64 `json:"idleSeconds"`
	ScrollSeconds          float64 `json:"scrollSeconds"`
	GlideVelocityDipPerSec float64 `json:"glideVelocityDipPerSec"`
	FlingVelocityDipPerSec float64 `json:"flingVelocityDipPerSec"`
	WorkspaceName          string  `json:"workspaceName,omitempty"`
	WorkspaceEntryFile     string  `json:"workspaceEntryFile,omitempty"`
	MediumFileBytes        int64   `json:"mediumFileBytes"`
	MediumFileLines        int     `json:"mediumFileLines"`
	LargeFileBytes         int64   `json:"largeFileBytes"`
	LargeFileLines         int     `json:"largeFileLines"`
}

// MethodNotes documents units and measurement definitions inline so charts and
// dashboards can display methodology tooltips directly from the JSON file.
type MethodNotes struct {
	Units           string `json:"units"`
	Startup         string `json:"startup"`
	Workspace       string `json:"workspace"`
	Idle            string `json:"idle"`
	MemoryTimeline  string `json:"memoryTimeline"`
	LargeFileOpen   string `json:"largeFileOpen"`
	LargeFileScroll string `json:"largeFileScroll"`
}

// AppInfo records metadata about the tested MTE binary.
type AppInfo struct {
	Name       string `json:"name"`
	BinarySize uint64 `json:"binarySize"`
}

// Scenes holds the measured metrics grouped by scenario.
type Scenes struct {
	Startup         *StartupScene         `json:"startup,omitempty"`
	Workspace       *WorkspaceScene       `json:"workspace,omitempty"`
	MediumFileOpen  *FileOpenScene        `json:"mediumFileOpen,omitempty"`
	LargeFileOpen   *LargeFileOpenScene   `json:"largeFileOpen,omitempty"`
	LargeFileScroll *LargeFileScrollScene `json:"largeFileScroll,omitempty"`
}

// Series is a metric's median, range, and per-run samples across runs.
type Series struct {
	Median float64   `json:"median"`
	Low    float64   `json:"low"`
	High   float64   `json:"high"`
	Runs   []float64 `json:"runs"`
}

// StartupScene measures cold launch to first visible frame and idle overhead.
type StartupScene struct {
	FirstFrameMs      Series `json:"firstFrameMs"`
	SettledFrameMs    Series `json:"settledFrameMs"`
	PeakMemory        Series `json:"peakMemory"`
	IdleMemory        Series `json:"idleMemory"`
	IdleCpuMsPerSec   Series `json:"idleCpuMsPerSec"`
	IdleCpuPercent    Series `json:"idleCpuPercent"`
	IdleWakeupsPerSec Series `json:"idleWakeupsPerSec"`
	IdleFramesPerSec  Series `json:"idleFramesPerSec"`
}

// WorkspaceScene measures resident memory and idle cost with a real project open.
type WorkspaceScene struct {
	WorkspaceName     string `json:"workspaceName"`
	EntryFile         string `json:"entryFile,omitempty"`
	FirstFrameMs      Series `json:"firstFrameMs"`
	PeakMemory        Series `json:"peakMemory"`
	IdleMemory        Series `json:"idleMemory"`
	IdleCpuMsPerSec   Series `json:"idleCpuMsPerSec"`
	IdleCpuPercent    Series `json:"idleCpuPercent"`
	IdleWakeupsPerSec Series `json:"idleWakeupsPerSec"`
	IdleFramesPerSec  Series `json:"idleFramesPerSec"`
}

// FileOpenScene measures opening a text file from cold launch.
type FileOpenScene struct {
	FileBytes       int64  `json:"fileBytes"`
	Lines           int    `json:"lines"`
	ColdToVisibleMs Series `json:"coldToVisibleMs"`
	LoadDeltaMs     Series `json:"loadDeltaMs"`
}

// LargeFileOpenScene extends FileOpenScene with idle footprint and core breakdown.
type LargeFileOpenScene struct {
	FileBytes       int64           `json:"fileBytes"`
	Lines           int             `json:"lines"`
	ColdToVisibleMs Series          `json:"coldToVisibleMs"`
	LoadDeltaMs     Series          `json:"loadDeltaMs"`
	IdleMemory      *Series         `json:"idleMemory,omitempty"`
	IdleCpuPercent  *Series         `json:"idleCpuPercent,omitempty"`
	CoreBreakdownMs CoreBreakdownMs `json:"coreBreakdownMs"`
}

// CoreBreakdownMs breaks down pure in-memory file loading stages (in ms).
type CoreBreakdownMs struct {
	ReadFile   float64 `json:"readFile"`
	SHA256     float64 `json:"sha256"`
	UTF8Decode float64 `json:"utf8Decode"`
	NewBuffer  float64 `json:"newBuffer"`
	Total      float64 `json:"total"`
}

// LargeFileScrollScene measures scrolling smoothness, CPU cost, and peak memory.
type LargeFileScrollScene struct {
	FileBytes      int64             `json:"fileBytes"`
	Lines          int               `json:"lines"`
	ScrollVerified bool              `json:"scrollVerified"`
	Glide          ScrollGlideResult `json:"glide"`
	Fling          ScrollFlingResult `json:"fling"`
}

// ScrollGlideResult summarizes steady continuous touchpad scrolling.
type ScrollGlideResult struct {
	FPS           Series `json:"fps"`
	CpuMsPerFrame Series `json:"cpuMsPerFrame"`
	P50Ms         Series `json:"p50Ms"`
	P99Ms         Series `json:"p99Ms"`
	MaxMs         Series `json:"maxMs"`
	MissedFrames  Series `json:"missedFrames"`
	EndMemory     Series `json:"endMemory"`
	PeakMemory    Series `json:"peakMemory"`
}

// ScrollFlingResult summarizes high-velocity momentum scrolling.
type ScrollFlingResult struct {
	FPS           Series `json:"fps"`
	CpuMsPerFrame Series `json:"cpuMsPerFrame"`
	P99Ms         Series `json:"p99Ms"`
	PeakMemory    Series `json:"peakMemory"`
}

// MemoryTimeline records physical footprint convergence over time.
type MemoryTimeline struct {
	Empty     []MemoryPoint `json:"empty,omitempty"`
	Workspace []MemoryPoint `json:"workspace,omitempty"`
	LargeFile []MemoryPoint `json:"largeFile,omitempty"`
}

// MemoryPoint is one sample in a MemoryTimeline.
type MemoryPoint struct {
	Sec       int    `json:"sec"`
	Footprint uint64 `json:"footprint"`
	Peak      uint64 `json:"peak"`
}

// Pacing summarizes frame delivery timing for one scroll sample.
type Pacing struct {
	Frames        int
	Missed        int
	FPS           float64
	P50Ms         float64
	P99Ms         float64
	MaxMs         float64
	CpuMsPerFrame float64
	CpuTotalMs    float64
	EndMemory     uint64
	PeakMemory    uint64
	Seconds       float64
}

func defaultMethodNotes() MethodNotes {
	return MethodNotes{
		Units:           "memory and sizes in bytes (phys_footprint matching Activity Monitor); durations in milliseconds; CPU percent relative to 1 core (100% = 1000 ms/s)",
		Startup:         "exec to max(first Metal GPUEndTime, window onScreen via CGWindowListCopyWindowInfo) with -_NS_4445425547 NO; idle measured for 5s starting 5s after first frame with readback disabled",
		Workspace:       "open the current project repository and a representative source file with isolated HOME/XDG_RUNTIME_DIR; measure first frame, settled resident memory, peak memory, and 5s idle CPU",
		Idle:            "whole-process CPU time (user+system), phys_footprint, and wakeups via proc_pid_rusage (rusage_info_v4) over a 5s settled window",
		MemoryTimeline:  "phys_footprint and lifetime peak sampled every 5 seconds for 12 samples (5s to 60s) after window appears (empty window, current project workspace, and large log file), readback disabled",
		LargeFileOpen:   "exec with file path to first frame whose editor viewport ROI hash matches settled content (readback enabled); core breakdown times ReadFile, SHA-256, UTF-8 validation, and editor.NewBuffer",
		LargeFileScroll: "touchpad glide (480 DIP/s, 1s warmup + 5s measured) and fling (8000 DIP/s decaying over 1s) posted via frames.m with readback disabled; FPS and P50/P99 from MTLDrawable.presentedTime, CPU/frame and peak memory from proc_pid_rusage",
	}
}

func seriesOf(samples []float64) Series {
	if len(samples) == 0 {
		return Series{Runs: []float64{}}
	}
	s := slices.Clone(samples)
	slices.Sort(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	return Series{
		Median: m,
		Low:    s[0],
		High:   s[len(s)-1],
		Runs:   slices.Clone(samples),
	}
}

func pacingOf(shown []uint64, from, to uint64, refresh time.Duration) Pacing {
	pc := Pacing{Seconds: float64(to-from) / 1e9}
	if len(shown) == 0 {
		if refresh > 0 && to > from {
			pc.Missed = int(float64(to-from) / float64(refresh))
		}
		return pc
	}
	pc.Frames = len(shown)
	var gaps []float64
	period := float64(refresh)
	for i := 1; i < len(shown); i++ {
		if shown[i] < shown[i-1] {
			continue
		}
		g := float64(shown[i] - shown[i-1])
		gaps = append(gaps, g/1e6)
		if period > 0 {
			if n := int(math.Round(g/period)) - 1; n > 0 {
				pc.Missed += n
			}
		}
	}
	if period > 0 && to > shown[len(shown)-1] {
		if tail := float64(to - shown[len(shown)-1]); tail > 1.5*period {
			pc.Missed += int(tail/period) - 1
		}
	}
	if len(gaps) > 0 {
		s := slices.Clone(gaps)
		slices.Sort(s)
		pc.P50Ms = s[len(s)/2]
		pc.P99Ms = s[int(float64(len(s)-1)*0.99)]
		pc.MaxMs = s[len(s)-1]
	}
	if span := float64(shown[len(shown)-1] - shown[0]); span > 0 {
		pc.FPS = float64(len(shown)-1) / (span / 1e9)
	}
	return pc
}

var (
	logLevels = [...]string{"INFO ", "DEBUG", "WARN ", "ERROR"}
	logComps  = [...]string{"http.server", "db.pool", "auth.jwt", "cache.lru", "worker.io", "editor.buf"}
	logMsgs   = [...]string{
		"request completed path=/api/v2/documents status=200 latency=4.21ms",
		"flush batch committed entries=128 wal_offset=984210 duration=1.83ms",
		"cache lookup miss key=session:8f3a91c0 fallback=primary_store",
		"retrying upstream connection attempt=2 backoff=150ms peer=10.0.4.18",
	}
)

func formatLogLine(buf []byte, i int) []byte {
	buf = buf[:0]
	return fmt.Appendf(buf, "2026-12-23T16:%02d:%02d.%03dZ [%s] %s [%07d] %s\n",
		(i/60000)%60, (i/1000)%60, i%1000,
		logLevels[i%len(logLevels)], logComps[i%len(logComps)], i+1, logMsgs[i%len(logMsgs)])
}

// generateLogFile writes targetLines deterministic realistic log lines.
func generateLogFile(path string, targetLines int) (int64, int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 4<<20)
	lineBuf := make([]byte, 0, 160)
	var total int64
	for i := range targetLines {
		lineBuf = formatLogLine(lineBuf, i)
		n, err := w.Write(lineBuf)
		if err != nil {
			return 0, 0, err
		}
		total += int64(n)
	}
	if err := w.Flush(); err != nil {
		return 0, 0, err
	}
	return total, targetLines, nil
}

// generateLogFileToBytes writes deterministic realistic UTF-8 log lines until
// the file reaches at least targetBytes.
func generateLogFileToBytes(path string, targetBytes int64) (int64, int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 4<<20)
	lineBuf := make([]byte, 0, 160)
	var total int64
	lines := 0
	for total < targetBytes {
		lineBuf = formatLogLine(lineBuf, lines)
		n, err := w.Write(lineBuf)
		if err != nil {
			return 0, 0, err
		}
		total += int64(n)
		lines++
	}
	if err := w.Flush(); err != nil {
		return 0, 0, err
	}
	return total, lines, nil
}

var (
	goDirectiveRe = regexp.MustCompile(`(?m)^go\s+(\S+)`)
	mygoRequireRe = regexp.MustCompile(`github\.com/egoist/mygo\s+(\S+)`)
)

func readRepoVersions(root string) Versions {
	var v Versions
	if raw, err := os.ReadFile(filepath.Join(root, "mygo.json")); err == nil {
		var cfg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &cfg) == nil {
			v.MTE = strings.TrimSpace(cfg.Version)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		if m := goDirectiveRe.FindSubmatch(raw); m != nil {
			v.Go = string(m[1])
		}
		if m := mygoRequireRe.FindSubmatch(raw); m != nil {
			v.MyGo = strings.TrimPrefix(string(m[1]), "v")
		}
	}
	return v
}

func timelineMarks(intervalSec, samples int) []int {
	if intervalSec <= 0 || samples <= 0 {
		return nil
	}
	marks := make([]int, samples)
	for i := range samples {
		marks[i] = (i + 1) * intervalSec
	}
	return marks
}

func parseSceneFilter(raw string) map[string]bool {
	all := []string{"startup", "workspace", "timeline", "open", "scroll"}
	out := make(map[string]bool, len(all))
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "all" {
		for _, k := range all {
			out[k] = true
		}
		return out
	}
	for part := range strings.SplitSeq(raw, ",") {
		if name := strings.ToLower(strings.TrimSpace(part)); name != "" {
			out[name] = true
		}
	}
	return out
}
