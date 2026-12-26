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

type lspHealthCandidate struct {
	name        string
	command     []string
	auxiliary   bool
	programPath string
	fromProject bool
	version     string
	kind        lspHealthKind
	detail      string
	install     *lspInstallPlan
}

func (c lspHealthCandidate) Equal(other lspHealthCandidate) bool {
	if c.name != other.name || !slices.Equal(c.command, other.command) ||
		c.auxiliary != other.auxiliary || c.programPath != other.programPath ||
		c.fromProject != other.fromProject || c.version != other.version ||
		c.kind != other.kind || c.detail != other.detail {
		return false
	}
	return installPlanEqual(c.install, other.install)
}

type lspHealthEntry struct {
	key           string
	label         string
	langID        string
	auxiliary     bool
	serverName    string
	programPath   string
	fromProject   bool
	version       string
	kind          lspHealthKind
	detail        string
	install       *lspInstallPlan
	candidates    []lspHealthCandidate
	configured    bool
	configuredCmd []string
}

func installPlanEqual(a, b *lspInstallPlan) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a != nil {
		return a.serverName == b.serverName &&
			a.status == b.status &&
			a.commandLine() == b.commandLine()
	}
	return true
}

func (e lspHealthEntry) Equal(other lspHealthEntry) bool {
	if e.key != other.key || e.label != other.label || e.langID != other.langID ||
		e.auxiliary != other.auxiliary || e.serverName != other.serverName ||
		e.programPath != other.programPath || e.fromProject != other.fromProject ||
		e.version != other.version || e.kind != other.kind || e.detail != other.detail ||
		e.configured != other.configured || !slices.Equal(e.configuredCmd, other.configuredCmd) ||
		!slices.EqualFunc(e.candidates, other.candidates, lspHealthCandidate.Equal) {
		return false
	}
	return installPlanEqual(e.install, other.install)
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
	{key: "vue", label: "Vue", langID: "vue", sample: "App.vue"},
	{key: "svelte", label: "Svelte", langID: "svelte", sample: "App.svelte"},
	{key: "go", label: "Go", langID: "go", sample: "main.go"},
	{key: "python", label: "Python", langID: "python", sample: "main.py"},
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

func candidateMatchesCommand(cand lspHealthCandidate, cmd []string) bool {
	if len(cmd) == 0 || len(cand.command) == 0 {
		return false
	}
	if slices.Equal(cand.command, cmd) {
		return true
	}
	base := strings.TrimSuffix(filepath.Base(cmd[0]), ".exe")
	return base == cand.name && slices.Equal(cand.command[1:], cmd[1:])
}

func applyCandidateToEntry(entry *lspHealthEntry, cand lspHealthCandidate) {
	entry.serverName = cand.name
	entry.programPath = cand.programPath
	entry.fromProject = cand.fromProject
	entry.version = cand.version
	entry.kind = cand.kind
	entry.detail = cand.detail
	entry.install = cand.install
}

func probeCandidateLSPHealth(
	ctx context.Context,
	wsRoot, filePath, langID string,
	srvDef builtinLSPServer,
	env []string,
) lspHealthCandidate {
	cand := lspHealthCandidate{
		name:      srvDef.name,
		command:   slices.Clone(srvDef.command),
		auxiliary: srvDef.auxiliary,
	}
	root := lspProjectRootForLanguage(wsRoot, filePath, langID, srvDef.rootMarkers)

	if srvDef.name == tsNativeProgram {
		prog, fromProject, found := findNativeTypeScript7(root, wsRoot, env)
		if !found {
			cand.kind = lspHealthMissing
			cand.install = resolveLSPInstallPlan(root, langID, srvDef.name, env)
			if cand.install != nil {
				cand.detail = cand.install.instructions()
			}
			return cand
		}
		cand.programPath = prog
		cand.fromProject = fromProject
		tmp := lspHealthEntry{langID: langID, fromProject: fromProject}
		fillHealthVersion(ctx, &tmp, prog, srvDef, root, wsRoot, env, false)
		cand.kind = tmp.kind
		cand.version = tmp.version
		cand.detail = tmp.detail
		cand.install = tmp.install
		return cand
	}

	prog, fromProject, found := findExecutableWithOrigin(srvDef.command[0], root, wsRoot, srvDef.localPaths, env)
	if !found {
		cand.kind = lspHealthMissing
		cand.install = resolveLSPInstallPlan(root, langID, srvDef.name, env)
		if cand.install != nil {
			cand.detail = cand.install.instructions()
		}
		return cand
	}
	cand.programPath = prog
	cand.fromProject = fromProject

	if srvDef.name == tsServerProgram {
		tsLib := tsProjectLib(root)
		if tsLib != "" && !isRegularFile(filepath.Join(tsLib, "tsserver.js")) {
			cand.kind = lspHealthUnsupported
			cand.detail = loc.LspTypescriptNoTsserver()
			cand.install = resolveLSPInstallPlan(root, langID, srvDef.name, env)
			return cand
		}
	}

	tmp := lspHealthEntry{langID: langID, fromProject: fromProject}
	fillHealthVersion(ctx, &tmp, prog, srvDef, root, wsRoot, env, false)
	cand.kind = tmp.kind
	cand.version = tmp.version
	cand.detail = tmp.detail
	cand.install = tmp.install
	return cand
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
	cfg, hasCfg := lookupLSPServerConfig(configs, target.langID)

	if target.auxiliary != "" {
		if hasCfg && cfg.IsDisabled() {
			entry.kind = lspHealthDisabled
			entry.detail = loc.LspDisabledLabel()
			return entry
		}
		srvDef, ok := builtinServerNamed(target.auxiliary)
		if !ok {
			entry.kind = lspHealthMissing
			return entry
		}
		cand := probeCandidateLSPHealth(ctx, wsRoot, filePath, target.langID, srvDef, env)
		applyCandidateToEntry(&entry, cand)
		return entry
	}

	// Probe all built-in candidates for this language so the Settings dropdown
	// can show every installed/uninstalled server and let the user choose.
	for _, srvDef := range builtinServersForLanguage(target.langID) {
		entry.candidates = append(entry.candidates, probeCandidateLSPHealth(ctx, wsRoot, filePath, target.langID, srvDef, env))
	}

	if hasCfg && cfg.IsDisabled() {
		entry.configured = true
		entry.kind = lspHealthDisabled
		entry.detail = loc.LspDisabledLabel()
		return entry
	}

	if hasCfg && len(cfg.Command) > 0 {
		entry.configured = true
		entry.configuredCmd = slices.Clone(cfg.Command)
		for _, cand := range entry.candidates {
			if candidateMatchesCommand(cand, cfg.Command) {
				applyCandidateToEntry(&entry, cand)
				return entry
			}
		}
	}

	res := resolveLSPServerDetailed(wsRoot, filePath, target.langID, configs, wsConfigs, env, nil)
	if res.server == nil {
		if res.unsupportedReason != "" {
			// Distinguish an actual TypeScript 7 project from a non-TS workspace
			// where typescript-language-server is installed globally without global
			// typescript: surface the installed binary as ready instead of claiming TS 7.
			if !entry.configured {
				for _, cand := range entry.candidates {
					if !cand.auxiliary && cand.kind == lspHealthReady {
						applyCandidateToEntry(&entry, cand)
						return entry
					}
				}
			}
			entry.install = res.install
			entry.kind = lspHealthUnsupported
			entry.detail = res.unsupportedReason
			if res.install != nil {
				entry.serverName = res.install.serverName
			}
			return entry
		}
		entry.install = res.install
		entry.kind = lspHealthMissing
		if res.missingCmd != "" {
			entry.serverName = filepath.Base(res.missingCmd)
			entry.detail = loc.LspMissingCommand(res.missingCmd)
		} else if res.install != nil {
			entry.serverName = res.install.serverName
			entry.detail = res.install.instructions()
		} else if len(entry.candidates) > 0 {
			entry.serverName = entry.candidates[0].name
		}
		return entry
	}

	for _, cand := range entry.candidates {
		if cand.name == res.server.name && cand.programPath == res.server.command[0] {
			applyCandidateToEntry(&entry, cand)
			return entry
		}
	}

	entry.serverName = res.server.name
	entry.programPath = res.server.command[0]
	entry.fromProject = res.server.fromProject
	srvDef, _ := builtinServerNamed(res.server.name)
	fillHealthVersion(ctx, &entry, res.server.command[0], srvDef, res.server.root, wsRoot, res.server.env, res.server.fromWorkspaceConfig)
	return entry
}

func fillHealthVersion(ctx context.Context, entry *lspHealthEntry, prog string, def builtinLSPServer, root, wsRoot string, env []string, fromWorkspaceConfig bool) {
	// Security boundary: never execute project-local binaries or workspace-defined
	// commands/env during passive Settings health probing.
	if len(def.versionArgs) == 0 || entry.fromProject || fromWorkspaceConfig || isInsideProjectRoots(prog, root, wsRoot) {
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

func shortenHomePath(p string) string {
	if p == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	home = filepath.Clean(home)
	clean := filepath.Clean(p)
	if clean == home {
		return "~"
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(clean, home+sep) {
		return "~" + clean[len(home):]
	}
	return p
}

func lspSelectorMatchedCandidate(entry lspHealthEntry) int {
	if entry.kind == lspHealthDisabled {
		return -1
	}
	if entry.configured && len(entry.configuredCmd) > 0 {
		for i, cand := range entry.candidates {
			if candidateMatchesCommand(cand, entry.configuredCmd) {
				return i
			}
		}
		return -1
	}
	if entry.kind == lspHealthMissing || entry.serverName == "" {
		return -1
	}
	for i, cand := range entry.candidates {
		if cand.name == entry.serverName {
			return i
		}
	}
	return -1
}

func lspSelectorButtonLabel(entry lspHealthEntry, matchedIdx int) string {
	if entry.kind == lspHealthDisabled {
		return loc.LspDisabledLabel()
	}
	if matchedIdx >= 0 && matchedIdx < len(entry.candidates) {
		return entry.candidates[matchedIdx].name
	}
	if entry.configured && len(entry.configuredCmd) > 0 {
		return filepath.Base(entry.configuredCmd[0])
	}
	if entry.serverName != "" && entry.kind != lspHealthMissing {
		return entry.serverName
	}
	return loc.AutoDetect()
}

// lspHealthStatusPanel renders the live language server detection, version,
// candidate selection, and one-click install dashboard inside Settings.
func (a *app) lspHealthStatusPanel(scope int, onEditCustom func(langID string)) {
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
		var wsConfigs map[string]settings.LSPServerConfig
		if scope == workspaceScope {
			wsConfigs = a.prefs.lspServerLayer(workspaceScope)
		}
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

	type probeKey struct {
		rev  int
		user string
		work string
	}
	// Trigger initial detection and refresh whenever LSP state or lsp.servers changes.
	ui.Watch(func() probeKey {
		return probeKey{
			rev:  a.lsp.revision.Get(),
			user: a.prefs.layers[userScope].Get()[settings.LSPServers],
			work: a.prefs.layers[workspaceScope].Get()[settings.LSPServers],
		}
	}, func(_, _ probeKey) {
		runProbe()
	})
	runProbe()

	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true),
		s.BorderWidth(1), a.border(tpLine), s.Radius(4), a.bg(tpPanelBG)).Children(func() {
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(30), s.PaddingX(10), s.Gap(8),
			s.BorderWidth(0, 0, 1, 0), a.border(tpLine)).Children(func() {
			ui.Text(loc.LspDetectedServers()).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
			ui.Show(checking.Get, func() {
				ui.Text(loc.LspCheckingServers()).Style(single, s.FontSize(11), s.TextColor(muted))
			})
			ui.Box().Style(flex)
			ui.ButtonBase().KeepFocus().Label(loc.LspRecheckServers()).
				Style(action, s.Height(22), s.PaddingX(8), s.Radius(3), a.fg(tpLink)).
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
				matchedIdx := lspSelectorMatchedCandidate(entry)
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.MinHeight(46), s.Padding(6, 10), s.Gap(10),
					a.themeStyle(tpHoverBG)).Children(func() {
					dotColor := tpMuted
					switch entry.kind {
					case lspHealthReady:
						dotColor = tpLink
					case lspHealthMissing, lspHealthVersionFailed, lspHealthUnsupported:
						dotColor = tpAmber
					}

					statusText := ""
					statusTip := entry.programPath
					switch entry.kind {
					case lspHealthReady:
						if entry.programPath != "" {
							statusText = shortenHomePath(entry.programPath)
						} else {
							statusText = entry.serverName
						}
						if entry.version != "" {
							statusText += " · " + entry.version
						}
						if entry.fromProject {
							statusText += " · " + loc.LspProjectLocalBadge()
						}
					case lspHealthDisabled:
						statusText = loc.LspDisabledLabel()
					case lspHealthVersionFailed, lspHealthUnsupported:
						prefix := entry.serverName
						if entry.programPath != "" {
							prefix = shortenHomePath(entry.programPath)
						}
						if prefix != "" {
							statusText = prefix + ": " + entry.detail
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

					ui.Column().Style(flex, s.Width(0), s.Gap(2)).Children(func() {
						ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), a.bg(dotColor), s.NoShrink(true))
							ui.Text(entry.label).Style(single, s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
						})
						ui.Text(statusText).Style(single, s.Width(s.Fill), s.Font("monospace"), s.FontSize(11.5), s.TextColor(muted), s.PaddingLeft(13)).Tooltip(statusTip)
					})

					ui.Row().Style(fixedRow, s.Gap(6), s.NoShrink(true)).Children(func() {
						if entry.install != nil && entry.install.available() {
							plan := *entry.install
							ui.ButtonBase().KeepFocus().Label(loc.LspInstallServer(plan.serverName)).Tooltip(plan.commandLine()).
								Style(action, s.Height(24), s.PaddingX(8), s.Radius(3), a.fg(tpLink), s.NoShrink(true)).
								OnClick(func() {
									a.prefs.open.Set(false)
									a.installLSP(&plan)
								}).Children(func() {
								ui.Text(loc.LspInstallButton()).Style(single, s.FontSize(11.5))
							})
						}
						if !entry.auxiliary {
							btnLabel := lspSelectorButtonLabel(entry, matchedIdx)
							ui.ButtonBase().Label(loc.LspSelectServer(entry.label)).
								Style(fixedRow, s.Height(26), s.MinWidth(148), s.MaxWidth(216), s.PaddingX(8), s.Gap(6),
									s.Radius(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
									a.themeStyle(tpHoverBG), s.NoShrink(true)).
								Menu(func(m *ui.Menu) {
									a.stylePopupMenu(m)
									for i, cand := range entry.candidates {
										cand := cand
										label := cand.name
										tip := shortenHomePath(cand.programPath)
										switch cand.kind {
										case lspHealthMissing:
											label = loc.LspNotInstalled(cand.name)
											tip = cand.detail
										case lspHealthVersionFailed, lspHealthUnsupported:
											label = loc.LspUnavailable(cand.name)
											tip = cand.detail
										}
										it := m.Item(label).Subtitle(strings.Join(cand.command, " ")).Checked(i == matchedIdx).
											OnClick(func() {
												a.selectLSPServerCandidate(scope, entry.langID, cand.command)
											})
										if tip != "" {
											it.Tooltip(tip)
										}
									}
									if len(entry.candidates) > 0 {
										m.Separator()
									}
									if entry.configured || matchedIdx < 0 {
										m.Item(loc.AutoDetect()).Checked(!entry.configured && matchedIdx < 0).
											OnClick(func() {
												a.resetLSPServerChoice(scope, entry.langID)
											})
									}
									isCustom := entry.configured && entry.kind != lspHealthDisabled && matchedIdx < 0
									customItem := m.Item(loc.LspCustomCommand()).Checked(isCustom).
										OnClick(func() {
											if onEditCustom != nil {
												onEditCustom(entry.langID)
											}
										})
									if isCustom && len(entry.configuredCmd) > 0 {
										customItem.Subtitle(strings.Join(entry.configuredCmd, " "))
									}
									m.Item(loc.LspDisableServer()).Checked(entry.kind == lspHealthDisabled).
										OnClick(func() {
											a.disableLSPServerChoice(scope, entry.langID)
										})
								}).
								Children(func() {
									ui.Text(btnLabel).Style(single, flex, s.FontSize(12), s.TextColor(pickStrong))
									icon(downIcon, 11).Style(s.TextColor(muted), s.NoShrink(true))
								})
						}
					})
				})
			})
		})
	})
}
