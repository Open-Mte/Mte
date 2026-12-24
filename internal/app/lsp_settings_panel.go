package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/osutil"
	"mte/internal/settings"
)

const lspVersionCheckTimeout = 4 * time.Second

type lspHealthKind uint8

const (
	lspHealthReady lspHealthKind = iota
	lspHealthMissing
	lspHealthVersionFailed
	lspHealthDisabled
	lspHealthUnsupported
)

type lspHealthEntry struct {
	key         string
	label       string
	langID      string
	auxiliary   bool
	serverName  string
	programPath string
	fromProject bool
	version     string
	kind        lspHealthKind
	detail      string
	install     *lspInstallPlan
}

func (e lspHealthEntry) Equal(other lspHealthEntry) bool {
	if e.key != other.key || e.label != other.label || e.langID != other.langID ||
		e.auxiliary != other.auxiliary || e.serverName != other.serverName ||
		e.programPath != other.programPath || e.fromProject != other.fromProject ||
		e.version != other.version || e.kind != other.kind || e.detail != other.detail {
		return false
	}
	if (e.install == nil) != (other.install == nil) {
		return false
	}
	if e.install != nil {
		return e.install.serverName == other.install.serverName &&
			e.install.status == other.install.status &&
			e.install.commandLine() == other.install.commandLine()
	}
	return true
}

type lspHealthTarget struct {
	key       string
	label     string
	langID    string
	sample    string // Synthetic filename for root resolution.
	auxiliary string // Non-empty for a built-in auxiliary server (e.g. oxlint, ruff).
}

var lspHealthTargets = []lspHealthTarget{
	{key: "typescript", label: "TypeScript / JavaScript", langID: "typescript", sample: "index.ts"},
	{key: "typescript:oxlint", label: "JS / TS Linter (oxlint)", langID: "typescript", sample: "index.ts", auxiliary: "oxlint"},
	{key: "vue", label: "Vue", langID: "vue", sample: "App.vue"},
	{key: "svelte", label: "Svelte", langID: "svelte", sample: "App.svelte"},
	{key: "go", label: "Go", langID: "go", sample: "main.go"},
	{key: "python", label: "Python", langID: "python", sample: "main.py"},
	{key: "python:ruff", label: "Python Linter (ruff)", langID: "python", sample: "main.py", auxiliary: "ruff"},
	{key: "rust", label: "Rust", langID: "rust", sample: "main.rs"},
	{key: "c", label: "C / C++", langID: "c", sample: "main.c"},
	{key: "zig", label: "Zig", langID: "zig", sample: "main.zig"},
	{key: "lua", label: "Lua", langID: "lua", sample: "init.lua"},
	{key: "swift", label: "Swift", langID: "swift", sample: "main.swift"},
	{key: "html", label: "HTML", langID: "html", sample: "index.html"},
	{key: "css", label: "CSS / SCSS / LESS", langID: "css", sample: "style.css"},
	{key: "json", label: "JSON", langID: "json", sample: "package.json"},
	{key: "yaml", label: "YAML", langID: "yaml", sample: "config.yaml"},
	{key: "toml", label: "TOML", langID: "toml", sample: "Cargo.toml"},
	{key: "shellscript", label: "Shell / Bash", langID: "shellscript", sample: "script.sh"},
	{key: "latex", label: "LaTeX", langID: "latex", sample: "main.tex"},
}

// probeAllLSPHealth inspects all built-in language servers and auxiliary
// linters concurrently off the UI thread.
func probeAllLSPHealth(ctx context.Context, wsRoot string, configs, wsConfigs map[string]settings.LSPServerConfig, env []string) []lspHealthEntry {
	results := make([]lspHealthEntry, len(lspHealthTargets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, target := range lspHealthTargets {
		i, target := i, target
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			results[i] = probeSingleLSPHealth(ctx, wsRoot, target, configs, wsConfigs, env)
		}()
	}
	wg.Wait()
	return results
}

func probeSingleLSPHealth(
	ctx context.Context,
	wsRoot string,
	target lspHealthTarget,
	configs, wsConfigs map[string]settings.LSPServerConfig,
	env []string,
) lspHealthEntry {
	entry := lspHealthEntry{
		key:       target.key,
		label:     target.label,
		langID:    target.langID,
		auxiliary: target.auxiliary != "",
	}
	filePath := ""
	if wsRoot != "" {
		filePath = filepath.Join(wsRoot, target.sample)
	}
	if cfg, ok := lookupLSPServerConfig(configs, target.langID); ok && cfg.IsDisabled() {
		entry.kind = lspHealthDisabled
		entry.detail = loc.LspDisabledLabel()
		return entry
	}

	if target.auxiliary != "" {
		srvDef, ok := builtinServerNamed(target.auxiliary)
		if !ok {
			entry.kind = lspHealthMissing
			return entry
		}
		root := lspProjectRootForLanguage(wsRoot, filePath, target.langID, srvDef.rootMarkers)
		prog, fromProject, found := findExecutableWithOrigin(srvDef.command[0], root, wsRoot, srvDef.localPaths, env)
		if !found {
			entry.serverName = srvDef.name
			entry.kind = lspHealthMissing
			entry.install = resolveLSPInstallPlan(root, target.langID, srvDef.name, env)
			if entry.install != nil {
				entry.detail = entry.install.instructions()
			}
			return entry
		}
		entry.serverName = srvDef.name
		entry.programPath = prog
		entry.fromProject = fromProject
		fillHealthVersion(ctx, &entry, prog, srvDef, root, env)
		return entry
	}

	res := resolveLSPServerDetailed(wsRoot, filePath, target.langID, configs, wsConfigs, env, nil)
	if res.server == nil {
		entry.install = res.install
		if res.unsupportedReason != "" {
			entry.kind = lspHealthUnsupported
			entry.detail = res.unsupportedReason
			if res.install != nil {
				entry.serverName = res.install.serverName
			}
			return entry
		}
		entry.kind = lspHealthMissing
		if res.missingCmd != "" {
			entry.serverName = filepath.Base(res.missingCmd)
			entry.detail = loc.LspMissingCommand(res.missingCmd)
		} else if res.install != nil {
			entry.serverName = res.install.serverName
			entry.detail = res.install.instructions()
		}
		return entry
	}

	entry.serverName = res.server.name
	entry.programPath = res.server.command[0]
	entry.fromProject = res.server.fromProject
	srvDef, _ := builtinServerNamed(res.server.name)
	fillHealthVersion(ctx, &entry, res.server.command[0], srvDef, res.server.root, res.server.env)
	return entry
}

func fillHealthVersion(ctx context.Context, entry *lspHealthEntry, prog string, def builtinLSPServer, root string, env []string) {
	if len(def.versionArgs) == 0 {
		entry.kind = lspHealthReady
		return
	}
	ver, ok, errText := queryLSPVersion(ctx, prog, def.versionArgs, env)
	if ok {
		entry.kind = lspHealthReady
		entry.version = ver
		return
	}
	// Match Winc: detect rustup proxy without installed rust-analyzer component.
	if def.name == "rust-analyzer" && rustupMissingAnalyzer(ctx, prog, env) {
		entry.kind = lspHealthMissing
		entry.install = resolveLSPInstallPlan(root, entry.langID, "rust-analyzer", env)
		if entry.install != nil {
			entry.detail = entry.install.instructions()
		} else {
			entry.detail = errText
		}
		return
	}
	entry.kind = lspHealthVersionFailed
	entry.detail = errText
}

func queryLSPVersion(parent context.Context, program string, args, env []string) (version string, ok bool, errText string) {
	ctx, cancel := context.WithTimeout(parent, lspVersionCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = os.TempDir()
	cmd.Env = env
	osutil.HideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	firstLine := func(raw []byte) string {
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				if len(line) > 80 {
					return line[:80] + "…"
				}
				return line
			}
		}
		return ""
	}
	if err == nil {
		ver := firstLine(stdout.Bytes())
		if ver == "" {
			ver = firstLine(stderr.Bytes())
		}
		return ver, true, ""
	}
	reason := firstLine(stderr.Bytes())
	if reason == "" {
		reason = firstLine(stdout.Bytes())
	}
	if reason == "" {
		reason = err.Error()
	}
	return "", false, reason
}

func rustupMissingAnalyzer(parent context.Context, analyzerPath string, env []string) bool {
	rustup, ok := findExecutableInPath("rustup", env)
	if !ok || filepath.Dir(rustup) != filepath.Dir(analyzerPath) {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, lspVersionCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, rustup, "component", "list", "--installed")
	cmd.Dir = os.TempDir()
	cmd.Env = mergeEnv(env, map[string]string{"RUSTUP_AUTO_INSTALL": "0"})
	osutil.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	lines := 0
	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines++
		if line == "rust-analyzer" || strings.HasPrefix(line, "rust-analyzer-") {
			return false
		}
	}
	return lines > 0
}

// lspHealthStatusPanel renders the live language server detection, version,
// and one-click install dashboard inside Settings -> Editor -> LSP.
func (a *app) lspHealthStatusPanel(scope int) {
	entries := ui.NewSignalFunc([]lspHealthEntry(nil), func(x, y []lspHealthEntry) bool {
		return slices.EqualFunc(x, y, lspHealthEntry.Equal)
	})
	checking := ui.NewSignal(false)
	var cancelProbe context.CancelFunc
	var seq uint64
	c := ui.Current()

	runProbe := func() {
		if cancelProbe != nil {
			cancelProbe()
		}
		seq++
		mySeq := seq
		ctx, cancel := context.WithCancel(context.Background())
		cancelProbe = cancel
		checking.Set(true)
		wsRoot := a.root.Peek()
		configs := a.prefs.lspServersFor(scope)
		wsConfigs := a.prefs.lspServerLayer(workspaceScope)
		go func() {
			env := a.lsp.env()
			res := probeAllLSPHealth(ctx, wsRoot, configs, wsConfigs, env)
			cancel()
			c.Post(func() {
				if mySeq != seq {
					return
				}
				checking.Set(false)
				entries.Set(res)
			})
		}()
	}

	ui.OnCleanup(func() {
		seq++
		if cancelProbe != nil {
			cancelProbe()
			cancelProbe = nil
		}
	})

	// Trigger initial detection and refresh whenever LSP state or lsp.servers changes.
	ui.Watch(func() int {
		a.lsp.revision.Get()
		_ = a.prefs.layers[userScope].Get()[settings.LSPServers]
		_ = a.prefs.layers[workspaceScope].Get()[settings.LSPServers]
		return a.lsp.revision.Get()
	}, func(_, _ int) {
		runProbe()
	})
	runProbe()

	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.MarginBottom(10),
		s.BorderWidth(1), s.BorderColor(line), s.Radius(4), s.Background(panelBG)).Children(func() {
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(30), s.PaddingX(10), s.Gap(8),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
			ui.Text(loc.LspDetectedServers()).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
			ui.Show(checking.Get, func() {
				ui.Text(loc.LspCheckingServers()).Style(single, s.FontSize(11), s.TextColor(muted))
			})
			ui.Box().Style(flex)
			ui.ButtonBase().KeepFocus().Label(loc.LspRecheckServers()).
				Style(action, s.Height(22), s.PaddingX(8), s.Radius(3), s.TextColor(link)).
				OnClick(func() {
					if a.lsp.envFunc == nil {
						resetLoginShellEnv()
					}
					runProbe()
				}).Children(func() {
				ui.Text(loc.LspRecheckServers()).Style(single, s.FontSize(11.5))
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.PaddingY(4)).Children(func() {
			ui.For(entries.Get, func(e lspHealthEntry) string { return e.key }, func(e lspHealthEntry) {
				entry := e
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.MinHeight(26), s.Padding(2, 10), s.Gap(8),
					s.Hover(s.Background(hover))).Children(func() {
					dotColor := muted
					switch entry.kind {
					case lspHealthReady:
						dotColor = link
					case lspHealthMissing, lspHealthVersionFailed, lspHealthUnsupported:
						dotColor = amber
					}
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(dotColor), s.NoShrink(true))
					ui.Text(entry.label).Style(single, s.Width(155), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(pickStrong))

					statusText := ""
					statusTip := entry.programPath
					switch entry.kind {
					case lspHealthReady:
						statusText = entry.serverName
						if entry.version != "" {
							statusText += "  (" + entry.version + ")"
						}
						if entry.fromProject {
							statusText += " · " + loc.LspProjectLocalBadge()
						}
					case lspHealthDisabled:
						statusText = loc.LspDisabledLabel()
					case lspHealthVersionFailed, lspHealthUnsupported:
						if entry.serverName != "" {
							statusText = entry.serverName + ": " + entry.detail
						} else {
							statusText = entry.detail
						}
						statusTip = entry.detail
					case lspHealthMissing:
						if entry.serverName != "" {
							statusText = loc.LspNotInstalled(entry.serverName)
						} else {
							statusText = loc.LspNotInstalled("LSP")
						}
						if entry.detail != "" {
							statusTip = entry.detail
						}
					}
					ui.Text(statusText).Style(single, flex, s.Font("monospace"), s.FontSize(11.5), s.TextColor(muted)).Tooltip(statusTip)

					if entry.install != nil && entry.install.available() {
						plan := *entry.install
						ui.ButtonBase().KeepFocus().Label(loc.LspInstallServer(plan.serverName)).Tooltip(plan.commandLine()).
							Style(action, s.Height(22), s.PaddingX(8), s.Radius(3), s.TextColor(link), s.NoShrink(true)).
							OnClick(func() {
								a.prefs.open.Set(false)
								a.installLSP(&plan)
							}).Children(func() {
							ui.Text(loc.LspInstallButton()).Style(single, s.FontSize(11.5))
						})
					}
				})
			})
		})
	})
}
