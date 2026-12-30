package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"mte/internal/loc"
)

type lspInstallStatus uint8

const (
	// lspInstallAvailable means the required package manager is present and the
	// command can be executed immediately in the integrated terminal.
	lspInstallAvailable lspInstallStatus = iota
	// lspInstallMissingTool means no supported package manager for this server
	// was found on PATH; show instructions instead of running automatically.
	lspInstallMissingTool
	// lspInstallNeedsTypeScript means the project uses TypeScript 7 (no
	// tsserver.js), so typescript-language-server cannot be used directly.
	lspInstallNeedsTypeScript
)

type lspInstallPlan struct {
	serverName string
	langID     string
	via        string
	command    []string
	status     lspInstallStatus
	root       string
}

func (p *lspInstallPlan) available() bool {
	return p != nil && p.status == lspInstallAvailable && len(p.command) > 0
}

func (p *lspInstallPlan) commandLine() string {
	if p == nil {
		return ""
	}
	return strings.Join(p.command, " ")
}

func (p *lspInstallPlan) instructions() string {
	if p == nil {
		return ""
	}
	switch p.status {
	case lspInstallNeedsTypeScript:
		return loc.LspInstallTypescriptGuide(p.commandLine())
	case lspInstallMissingTool:
		return loc.LspInstallRequires(p.via, p.commandLine())
	default:
		return p.commandLine()
	}
}

func resolveLSPInstallPlan(projectRoot, langID, configuredProgram string, env []string) *lspInstallPlan {
	return resolveLSPInstallPlanForOS(projectRoot, langID, configuredProgram, env, runtime.GOOS)
}

func resolveLSPInstallPlanForOS(projectRoot, langID, configuredProgram string, env []string, goos string) *lspInstallPlan {
	var servers []builtinLSPServer
	if configuredProgram != "" {
		if !strings.ContainsRune(configuredProgram, filepath.Separator) && !strings.ContainsRune(configuredProgram, '/') {
			if srv, ok := builtinServerNamed(configuredProgram); ok {
				servers = append(servers, srv)
			}
		}
	} else {
		servers = builtinAutoServersForLanguage(langID)
	}
	if len(servers) == 0 {
		return nil
	}

	tsLib := tsProjectLib(projectRoot)
	hasTSPackage := tsLib != ""
	hasTSServer := hasTSPackage && isRegularFile(filepath.Join(tsLib, "tsserver.js"))
	isTS7Project := hasTSPackage && !hasTSServer

	var candidates []lspInstallPlan
	for _, srv := range servers {
		for _, way := range srv.installWays {
			if !way.fitsOS(goos) {
				continue
			}
			cmd := slices.Clone(way.command)
			status := lspInstallMissingTool
			if srv.name == tsServerProgram {
				if isTS7Project {
					status = lspInstallNeedsTypeScript
				} else if !hasTSServer {
					// Project has no local TypeScript installation yet: install
					// typescript alongside typescript-language-server so it works
					// immediately even for standalone JS/TS files.
					cmd = append(cmd, "typescript")
				}
			}
			candidates = append(candidates, lspInstallPlan{
				serverName: srv.name,
				langID:     langID,
				via:        way.via,
				command:    cmd,
				status:     status,
				root:       projectRoot,
			})
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	toolExists := make(map[string]bool)
	for i := range candidates {
		cand := &candidates[i]
		if cand.status != lspInstallMissingTool {
			continue
		}
		found, checked := toolExists[cand.via]
		if !checked {
			_, found = findExecutableInPath(cand.via, env)
			toolExists[cand.via] = found
		}
		if found {
			cand.status = lspInstallAvailable
			plan := *cand
			return &plan
		}
	}

	fallback := candidates[0]
	return &fallback
}

// installLSP executes a resolved installation plan inside a dedicated bottom
// terminal tab in the user's home directory, then refreshes LSP discovery when
// the installation succeeds.
func (a *app) installLSP(plan *lspInstallPlan) {
	if a == nil || plan == nil || !a.lsp.enabled(a) {
		return
	}
	if !plan.available() {
		if a.win != nil {
			a.notify(notificationRequest{
				Severity:    notificationInfo,
				Title:       loc.LspMissingServer(plan.serverName),
				Description: plan.instructions(),
				Source:      "LSP",
				Timeout:     12 * time.Second,
			})
		}
		return
	}
	home, _ := os.UserHomeDir()
	env := a.lsp.env()
	cmd := slices.Clone(plan.command)
	if resolvedTool, ok := findExecutableInPath(cmd[0], env); ok {
		cmd[0] = resolvedTool
	}
	title := loc.LspInstallServer(plan.serverName)
	planCopy := *plan
	a.runTerminalCommand(home, title, cmd, env, func(code int) {
		if code != 0 {
			if a.win != nil {
				a.notify(notificationRequest{
					Severity:    notificationWarning,
					Title:       loc.LspInstallFailed(planCopy.serverName),
					Description: planCopy.commandLine(),
					Source:      "LSP",
					Timeout:     10 * time.Second,
				})
			}
			return
		}
		a.lsp.onInstallCompleted(a, &planCopy)
	})
}
