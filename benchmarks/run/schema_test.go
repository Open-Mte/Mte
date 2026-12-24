package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSeriesOf(t *testing.T) {
	odd := seriesOf([]float64{30, 10, 50, 20, 40})
	if odd.Median != 30 || odd.Low != 10 || odd.High != 50 {
		t.Fatalf("unexpected odd series: %+v", odd)
	}
	if len(odd.Runs) != 5 || odd.Runs[0] != 30 || odd.Runs[4] != 40 {
		t.Fatalf("original run order should be preserved: %+v", odd.Runs)
	}

	even := seriesOf([]float64{40, 10, 30, 20})
	if even.Median != 25 || even.Low != 10 || even.High != 40 {
		t.Fatalf("unexpected even series: %+v", even)
	}

	empty := seriesOf(nil)
	if empty.Median != 0 || empty.Low != 0 || empty.High != 0 || len(empty.Runs) != 0 {
		t.Fatalf("unexpected empty series: %+v", empty)
	}
}

func TestPacingOf(t *testing.T) {
	refresh := time.Second / 60
	from := uint64(1_000_000_000)
	step := uint64(refresh)
	shown := make([]uint64, 60)
	for i := range shown {
		shown[i] = from + uint64(i+1)*step
	}
	to := shown[len(shown)-1] + step/2

	pc := pacingOf(shown, from, to, refresh)
	if pc.Frames != 60 || pc.Missed != 0 {
		t.Fatalf("expected 60 frames with 0 missed, got frames=%d missed=%d", pc.Frames, pc.Missed)
	}
	if math.Abs(pc.FPS-60.0) > 0.05 {
		t.Fatalf("expected ~60 fps, got %.3f", pc.FPS)
	}
	if math.Abs(pc.P99Ms-16.666) > 0.1 {
		t.Fatalf("expected ~16.67ms p99, got %.3f", pc.P99Ms)
	}

	// Simulate one dropped frame (double interval)
	shownDrop := append(append([]uint64{}, shown[:30]...), shown[31:]...)
	pcDrop := pacingOf(shownDrop, from, to, refresh)
	if pcDrop.Missed != 1 {
		t.Fatalf("expected 1 missed frame, got %d", pcDrop.Missed)
	}
	if pcDrop.MaxMs < 30 {
		t.Fatalf("expected maxMs >= 30ms for dropped frame, got %.2f", pcDrop.MaxMs)
	}
}

func TestGenerateLogFileAndTargetBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.log")
	size, lines, err := generateLogFile(path, 100)
	if err != nil {
		t.Fatalf("generateLogFile: %v", err)
	}
	if lines != 100 || size <= 0 {
		t.Fatalf("unexpected lines=%d size=%d", lines, size)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != size {
		t.Fatalf("file size mismatch: stat=%v want=%d", info, size)
	}

	sizedPath := filepath.Join(dir, "sized.log")
	const target = 64 << 10
	gotBytes, gotLines, err := generateLogFileToBytes(sizedPath, target)
	if err != nil {
		t.Fatalf("generateLogFileToBytes: %v", err)
	}
	if gotBytes < target || gotLines == 0 {
		t.Fatalf("expected >= %d bytes, got %d bytes (%d lines)", target, gotBytes, gotLines)
	}
	stat2, err := os.Stat(sizedPath)
	if err != nil || stat2.Size() != gotBytes {
		t.Fatalf("sized file mismatch: stat=%v want=%d", stat2, gotBytes)
	}
}

func TestReadRepoVersions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mygo.json"), []byte(`{"version":"0.1.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gomod := "module mte\n\ngo 1.27.3\n\nrequire (\n\tgithub.com/egoist/mygo v1.0.0-beta.14\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	v := readRepoVersions(dir)
	if v.MTE != "0.1.1" || v.Go != "1.27.3" || v.MyGo != "1.0.0-beta.14" {
		t.Fatalf("unexpected versions: %+v", v)
	}
}

func TestTimelineMarks(t *testing.T) {
	marks := timelineMarks(1, 60)
	if len(marks) != 60 || marks[0] != 1 || marks[59] != 60 {
		t.Fatalf("unexpected 1s timeline marks: len=%d first=%v last=%v", len(marks), marks[0], marks[len(marks)-1])
	}
	for i, got := range marks {
		if got != i+1 {
			t.Fatalf("marks[%d]=%d want %d", i, got, i+1)
		}
	}

	coarse := timelineMarks(5, 12)
	want := []int{5, 10, 15, 20, 25, 30, 35, 40, 45, 50, 55, 60}
	if len(coarse) != len(want) {
		t.Fatalf("len=%d want %d (%v)", len(coarse), len(want), coarse)
	}
	for i := range want {
		if coarse[i] != want[i] {
			t.Fatalf("coarse[%d]=%d want %d", i, coarse[i], want[i])
		}
	}
}

func TestParseSceneFilter(t *testing.T) {
	all := parseSceneFilter("all")
	for _, k := range []string{"startup", "workspace", "timeline", "open", "scroll"} {
		if !all[k] {
			t.Fatalf("expected %q enabled in all", k)
		}
	}
	sub := parseSceneFilter("workspace, scroll")
	if !sub["workspace"] || !sub["scroll"] || sub["timeline"] {
		t.Fatalf("unexpected subset filter: %+v", sub)
	}
}

func TestResultsJSONSchemaStability(t *testing.T) {
	res := Results{
		SchemaVersion: SchemaVersion,
		Date:          "2026-12-23T08:00:00Z",
		Commit:        "deadbeef",
		Machine:       Machine{OS: "macOS 26.2", Model: "Mac16,1", CPU: "Apple M4", CPUs: 10, Memory: 16 << 30, RefreshHz: 60},
		Versions:      Versions{MTE: "0.1.1", Go: "1.27.3", MyGo: "1.0.0-beta.14"},
		Method:        defaultMethodNotes(),
		App:           AppInfo{Name: "MTE", BinarySize: 31831424},
		Scenes: Scenes{
			Startup: &StartupScene{
				FirstFrameMs:   seriesOf([]float64{280, 290}),
				IdleMemory:     seriesOf([]float64{64 << 20}),
				IdleCpuPercent: seriesOf([]float64{0.02}),
			},
			Workspace: &WorkspaceScene{
				WorkspaceName: "mte",
				EntryFile:     "internal/app/workbench.go",
				FirstFrameMs:  seriesOf([]float64{320}),
				IdleMemory:    seriesOf([]float64{110 << 20}),
			},
		},
		MemoryTimeline: &MemoryTimeline{
			Empty:     []MemoryPoint{{Sec: 1, Footprint: 100 << 20, Peak: 150 << 20}},
			Workspace: []MemoryPoint{{Sec: 1, Footprint: 160 << 20, Peak: 200 << 20}},
			LargeFile: []MemoryPoint{{Sec: 1, Footprint: 400 << 20, Peak: 600 << 20}},
		},
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"schemaVersion", "date", "commit", "machine", "versions", "config", "method", "app", "scenes", "memoryTimeline"} {
		if _, ok := top[key]; !ok {
			t.Fatalf("missing required top-level JSON field %q", key)
		}
	}
}
