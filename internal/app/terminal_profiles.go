package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type terminalProfile struct {
	id   string
	name string
	path string
	args []string
}

func (p terminalProfile) command() []string {
	if p.path == "" {
		return nil
	}
	cmd := make([]string, 0, 1+len(p.args))
	cmd = append(cmd, p.path)
	cmd = append(cmd, p.args...)
	return cmd
}

type shellCandidate struct {
	id    string
	name  string
	paths []string
	bin   string
	args  []string
}

var knownTerminalProfileNames = map[string]string{
	"bash":       "bash",
	"zsh":        "zsh",
	"fish":       "fish",
	"sh":         "sh",
	"dash":       "dash",
	"ksh":        "ksh",
	"tcsh":       "tcsh",
	"csh":        "csh",
	"nu":         "nushell",
	"pwsh":       "PowerShell",
	"powershell": "Windows PowerShell",
	"cmd":        "Command Prompt",
	"git-bash":   "Git Bash",
	"wsl":        "WSL",
}

func isKnownTerminalProfileID(id string) bool {
	if _, ok := knownTerminalProfileNames[id]; ok {
		return true
	}
	return id != "" && !strings.ContainsAny(id, "/\\ \t\r\n")
}

func terminalProfileDisplayName(id string) string {
	if name, ok := knownTerminalProfileNames[id]; ok {
		return name
	}
	return id
}

func executableFileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func detectSystemTerminalProfiles(goos string) []terminalProfile {
	return detectTerminalProfiles(goos, os.Getenv("SHELL"), os.Getenv("COMSPEC"), os.Getenv, exec.LookPath, executableFileExists)
}

func detectTerminalProfiles(
	goos, envShell, comspec string,
	getenv func(string) string,
	lookPath func(string) (string, error),
	exists func(string) bool,
) []terminalProfile {
	if goos == "windows" {
		return detectWindowsTerminalProfiles(comspec, getenv, lookPath, exists)
	}
	return detectUnixTerminalProfiles(goos, envShell, lookPath, exists)
}

func detectWindowsTerminalProfiles(
	comspec string,
	getenv func(string) string,
	lookPath func(string) (string, error),
	exists func(string) bool,
) []terminalProfile {
	var profiles []terminalProfile
	add := func(id, name, path string, args ...string) {
		if path == "" {
			return
		}
		profiles = append(profiles, terminalProfile{id: id, name: name, path: path, args: args})
	}
	find := func(names ...string) string {
		for _, name := range names {
			if name == "" {
				continue
			}
			if filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
				if exists(name) {
					return name
				}
				continue
			}
			if p, err := lookPath(name); err == nil && p != "" {
				return p
			}
		}
		return ""
	}

	add("pwsh", "PowerShell", find("pwsh.exe"))
	add("powershell", "Windows PowerShell", find("powershell.exe"))
	add("cmd", "Command Prompt", find(comspec, "cmd.exe"))

	var gitBashPaths []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if dir := getenv(env); dir != "" {
			gitBashPaths = append(gitBashPaths, filepath.Join(dir, "Git", "bin", "bash.exe"))
		}
	}
	if dir := getenv("LocalAppData"); dir != "" {
		gitBashPaths = append(gitBashPaths, filepath.Join(dir, "Programs", "Git", "bin", "bash.exe"))
	}
	add("git-bash", "Git Bash", find(gitBashPaths...), "--login", "-i")
	add("wsl", "WSL", find("wsl.exe"))
	return profiles
}

func detectUnixTerminalProfiles(
	goos, envShell string,
	lookPath func(string) (string, error),
	exists func(string) bool,
) []terminalProfile {
	envShell = strings.TrimSpace(envShell)
	envBase := ""
	if envShell != "" && exists(envShell) {
		envBase = filepath.Base(envShell)
	} else {
		envShell = ""
	}

	var loginArgs []string
	if goos == "darwin" {
		loginArgs = []string{"-l"}
	}

	candidates := []shellCandidate{
		{id: "bash", name: "bash", bin: "bash", paths: []string{"/bin/bash", "/usr/bin/bash", "/opt/homebrew/bin/bash", "/usr/local/bin/bash"}, args: loginArgs},
		{id: "zsh", name: "zsh", bin: "zsh", paths: []string{"/bin/zsh", "/usr/bin/zsh", "/opt/homebrew/bin/zsh", "/usr/local/bin/zsh"}, args: loginArgs},
		{id: "fish", name: "fish", bin: "fish", paths: []string{"/opt/homebrew/bin/fish", "/usr/local/bin/fish", "/usr/bin/fish", "/bin/fish"}, args: loginArgs},
		{id: "pwsh", name: "PowerShell", bin: "pwsh", paths: []string{"/opt/homebrew/bin/pwsh", "/usr/local/bin/pwsh", "/usr/bin/pwsh"}, args: loginArgs},
		{id: "nu", name: "nushell", bin: "nu", paths: []string{"/opt/homebrew/bin/nu", "/usr/local/bin/nu", "/usr/bin/nu"}, args: loginArgs},
		{id: "sh", name: "sh", bin: "sh", paths: []string{"/bin/sh", "/usr/bin/sh"}, args: loginArgs},
	}

	var profiles []terminalProfile
	seen := make(map[string]bool, len(candidates)+1)

	resolve := func(c shellCandidate) string {
		if envShell != "" && envBase == c.id {
			return envShell
		}
		for _, p := range c.paths {
			if exists(p) {
				return p
			}
		}
		if p, err := lookPath(c.bin); err == nil && p != "" {
			return p
		}
		return ""
	}

	for _, c := range candidates {
		path := resolve(c)
		if path == "" {
			continue
		}
		seen[c.id] = true
		profiles = append(profiles, terminalProfile{
			id:   c.id,
			name: c.name,
			path: path,
			args: c.args,
		})
	}

	// Preserve a custom user login shell from $SHELL (for example tcsh, ksh, or dash).
	if envShell != "" && envBase != "" && !seen[envBase] {
		profiles = append(profiles, terminalProfile{
			id:   envBase,
			name: terminalProfileDisplayName(envBase),
			path: envShell,
			args: loginArgs,
		})
	}
	return profiles
}

func defaultTerminalProfile(profiles []terminalProfile, preferred, goos, envShell string) terminalProfile {
	if len(profiles) == 0 {
		return terminalProfile{}
	}
	if preferred != "" && preferred != "auto" {
		for _, p := range profiles {
			if p.id == preferred {
				return p
			}
		}
	}
	if goos == "windows" {
		for _, id := range []string{"pwsh", "powershell", "cmd"} {
			for _, p := range profiles {
				if p.id == id {
					return p
				}
			}
		}
		return profiles[0]
	}
	if envShell = strings.TrimSpace(envShell); envShell != "" {
		base := filepath.Base(envShell)
		for _, p := range profiles {
			if p.id == base {
				return p
			}
		}
	}
	fallback := []string{"sh", "bash", "zsh"}
	if goos == "darwin" {
		fallback = []string{"zsh", "bash", "sh"}
	}
	for _, id := range fallback {
		for _, p := range profiles {
			if p.id == id {
				return p
			}
		}
	}
	return profiles[0]
}

func (a *app) terminalProfiles() []terminalProfile {
	if a.terminals.detectProfiles != nil {
		return a.terminals.detectProfiles()
	}
	return detectSystemTerminalProfiles(a.platform())
}

func (a *app) terminalProfileOptions() []string {
	out := []string{"auto"}
	for _, p := range a.terminalProfiles() {
		out = append(out, p.id)
	}
	return out
}

func (a *app) defaultTerminalProfile(profiles []terminalProfile) terminalProfile {
	preferred := ""
	if a.prefs != nil {
		preferred = a.prefs.get(terminalDefaultProfile, workspaceScope)
	}
	return defaultTerminalProfile(profiles, preferred, a.platform(), os.Getenv("SHELL"))
}

func (a *app) activeDefaultTerminalProfile(profiles []terminalProfile) terminalProfile {
	preferred := ""
	if a.prefs != nil {
		preferred = a.pref(terminalDefaultProfile)
	}
	return defaultTerminalProfile(profiles, preferred, a.platform(), os.Getenv("SHELL"))
}

func (a *app) selectDefaultTerminalProfile(id string) {
	scope := userScope
	if a.prefs != nil && a.prefs.layers[workspaceScope].Peek()[terminalDefaultProfile] != "" {
		scope = workspaceScope
	}
	value := id
	if value == "auto" && scope == userScope {
		value = ""
	}
	a.changePreference(scope, terminalDefaultProfile, value)
}
