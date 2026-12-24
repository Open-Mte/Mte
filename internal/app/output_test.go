package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestOutputFilterParsingAndMatching(t *testing.T) {
	entries := []outputEntry{
		{id: 1, at: time.Unix(1_700_000_000, 0), level: outputLevelInfo, message: "> git status -z [10ms]"},
		{id: 2, at: time.Unix(1_700_000_001, 0), level: outputLevelInfo, message: "> git fetch [420ms]"},
		{id: 3, at: time.Unix(1_700_000_002, 0), level: outputLevelError, message: "> git push — authentication failed"},
	}

	got := filterOutputEntries(entries, "git, !status")
	if len(got) != 2 || got[0].id != 2 || got[1].id != 3 {
		t.Fatalf("filter 'git, !status' = %+v", got)
	}

	got = filterOutputEntries(entries, "fetch、push")
	if len(got) != 2 || got[0].id != 2 || got[1].id != 3 {
		t.Fatalf("Chinese comma filter = %+v", got)
	}

	got = filterOutputEntries(entries, "[ERROR]")
	if len(got) != 1 || got[0].id != 3 {
		t.Fatalf("case-insensitive level filter = %+v", got)
	}

	got = filterOutputEntries(entries, "!git")
	if len(got) != 0 {
		t.Fatalf("exclude-all filter = %+v", got)
	}
}

func TestOutputManagerChannelsAndDisambiguation(t *testing.T) {
	m := newOutputManager()
	specA := &resolvedLSPServer{
		key:  lspServerKey{root: "/tmp/svc-a", program: "gopls"},
		name: "gopls",
		root: "/tmp/svc-a",
	}
	specB := &resolvedLSPServer{
		key:  lspServerKey{root: "/tmp/svc-b", program: "gopls"},
		name: "gopls",
		root: "/tmp/svc-b",
	}
	metaA := lspOutputChannelMeta(specA)
	metaB := lspOutputChannelMeta(specB)
	m.ensureChannel(metaA)
	m.ensureChannel(metaB)

	channels := m.channelsSnapshot()
	if len(channels) != 4 {
		t.Fatalf("channels count = %d, want 4", len(channels))
	}
	if channels[0].id != outputChannelApp || channels[1].id != outputChannelGit {
		t.Fatalf("general channels should come first: %+v", channels[:2])
	}
	names := []string{channels[2].name, channels[3].name}
	if !slices.Equal(names, []string{"gopls (svc-a)", "gopls (svc-b)"}) {
		t.Fatalf("duplicate LSP names should be disambiguated: %v", names)
	}

	// Selecting an LSP channel and resetting workspace falls back to a valid channel.
	m.selectChannel(metaA.id)
	m.log(outputChannelGit, outputLevelInfo, "> git status [5ms]")
	m.resetWorkspace()
	if got := m.selected.Peek(); got != outputChannelApp {
		t.Fatalf("selected after resetWorkspace = %q, want %q", got, outputChannelApp)
	}
	if len(m.channelsSnapshot()) != 2 {
		t.Fatalf("workspace LSP channels should be cleared on reset: %+v", m.channelsSnapshot())
	}
	if len(m.activeChannelSnapshot(outputChannelGit).entries) != 0 {
		t.Fatal("Git channel entries should be cleared on workspace switch")
	}
}

func TestOutputPanelChannelSwitchingAndToolbar(t *testing.T) {
	root := t.TempDir()
	a, tt := testApp(t, root)
	// Wait for the startup Git repository discovery to finish before testing
	// the Git output channel so its probe log cannot arrive after Clear.
	until(t, tt, func() bool { return !a.scm.scanning.Peek() })
	a.output.clearChannel(outputChannelGit)

	// Populate built-in Git channel and an LSP channel.
	a.output.log(outputChannelGit, outputLevelInfo, "> git status -z [10ms]")
	a.output.log(outputChannelGit, outputLevelInfo, "> git fetch [420ms]")
	goplsMeta := lspOutputChannelMeta(&resolvedLSPServer{
		key:  lspServerKey{root: root, program: "gopls"},
		name: "gopls",
	})
	a.output.ensureChannel(goplsMeta)
	a.output.log(goplsMeta.id, outputLevelInfo, "gopls ready")

	// Open the Output panel directly (no LSP server required).
	a.showBottomTab(bottomTabOutput)
	tt.Frame()

	// Default channel is MTE and contains the workspace entry.
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "workspace: "+root) {
		t.Fatalf("expected MTE workspace output, got %q", joined)
	}
	if _, hasRestart := tt.AccessByRole(ui.RoleButton, loc.LspRestartServer()); hasRestart {
		t.Fatal("LSP restart button should not appear on non-LSP channel")
	}

	// Open channel dropdown and verify built-in + separator + LSP channel.
	click(t, tt, loc.OutputChannel())
	menu := openMenuLabels(tt)
	if !slices.Equal(menu, []string{"MTE", "Git", "-", "gopls"}) {
		t.Fatalf("channel menu = %v, want [MTE Git - gopls]", menu)
	}

	// Switch to Git channel.
	chooseMenuItem(t, tt, "Git")
	tt.Frame()
	joined = strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "> git status -z [10ms]") || !strings.Contains(joined, "> git fetch [420ms]") {
		t.Fatalf("expected Git output after switching channel, got %q", joined)
	}

	// Filter Git output to exclude status.
	a.output.filter.Set("!status")
	tt.Frame()
	joined = strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "> git status") || !strings.Contains(joined, "> git fetch [420ms]") {
		t.Fatalf("expected '!status' filter to hide status line, got %q", joined)
	}

	// Clear filter via toolbar button.
	click(t, tt, loc.OutputClearFilter())
	tt.Frame()
	if a.output.filter.Peek() != "" {
		t.Fatalf("filter should be cleared, got %q", a.output.filter.Peek())
	}

	// Toggle scroll lock.
	click(t, tt, loc.OutputLockScroll())
	if !a.output.scrollLocked.Peek() {
		t.Fatal("clicking lock scroll button did not lock scrolling")
	}
	click(t, tt, loc.OutputLockScroll())
	if a.output.scrollLocked.Peek() {
		t.Fatal("clicking lock scroll button again did not unlock scrolling")
	}

	// Clear Git channel output (other channels stay intact).
	click(t, tt, loc.OutputClear())
	tt.Frame()
	if !tt.HasText(loc.OutputEmpty("Git")) {
		t.Fatalf("expected empty message for Git channel, got %q", tt.Texts())
	}

	// Switch to LSP channel via showLSPOutputPanel.
	a.showLSPOutputPanel("gopls")
	tt.Frame()
	joined = strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "gopls ready") {
		t.Fatalf("expected gopls output after showLSPOutputPanel, got %q", joined)
	}
	if _, hasRestart := tt.AccessByRole(ui.RoleButton, loc.LspRestartServer()); !hasRestart {
		t.Fatal("LSP restart button should appear on LSP output channel")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity issues: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
