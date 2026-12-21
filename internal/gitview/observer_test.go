package gitview

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCommandLogFormatAndSanitize(t *testing.T) {
	ev := CommandLog{
		Args: []string{
			"--no-pager",
			"--no-optional-locks",
			"-c", "core.fsmonitor=false",
			"-c", "filter.lfs.clean=",
			"fetch",
			"https://alice:supersecret@example.com/repo.git",
			"my branch",
		},
		Duration: 42 * time.Millisecond,
	}
	got := ev.FormatCommand()
	if strings.Contains(got, "supersecret") {
		t.Fatalf("credential leaked in formatted command: %q", got)
	}
	if strings.Contains(got, "core.fsmonitor") || strings.Contains(got, "filter.lfs.clean") || strings.Contains(got, "--no-pager") {
		t.Fatalf("internal flags should be stripped: %q", got)
	}
	if !strings.HasPrefix(got, "> git fetch ") || !strings.HasSuffix(got, " [42ms]") {
		t.Fatalf("unexpected format: %q", got)
	}
	if !strings.Contains(got, `"my branch"`) {
		t.Fatalf("space-containing arg should be quoted: %q", got)
	}
}

func TestWithObserverRecordsReadCommands(t *testing.T) {
	repo := t.TempDir()
	if err := Init(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var logs []CommandLog
	ctx := WithObserver(t.Context(), func(ev CommandLog) {
		mu.Lock()
		logs = append(logs, ev)
		mu.Unlock()
	})
	if _, err := Read(ctx, repo); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(logs) == 0 {
		t.Fatal("expected observer to capture git commands")
	}
	sawStatus := false
	for _, ev := range logs {
		if strings.Contains(ev.FormatCommand(), "> git status ") {
			sawStatus = true
			break
		}
	}
	if !sawStatus {
		t.Fatalf("expected status command in observer logs, got %+v", logs)
	}
}
