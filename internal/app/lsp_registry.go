package app

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/pathutil"
	"mte/internal/settings"
)

type builtinLSPServer struct {
	name        string
	command     []string
	languages   []string
	section     string
	rootMarkers []string
	localPaths  []string // Relative paths checked under project/workspace root first.
}

// builtinLSPServers lists well-known external language servers that MTE can
// auto-detect when already installed on the user's machine. MTE never bundles
// or silently downloads language server binaries.
var builtinLSPServers = []builtinLSPServer{
	{
		name:        "gopls",
		command:     []string{"gopls"},
		languages:   []string{"go"},
		section:     "gopls",
		rootMarkers: []string{"go.work", "go.mod"},
	},
	{
		name:        "typescript-language-server",
		command:     []string{"typescript-language-server", "--stdio"},
		languages:   []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
		rootMarkers: []string{"tsconfig.json", "jsconfig.json", "package.json"},
		localPaths:  []string{"node_modules/.bin/typescript-language-server"},
	},
	{
		name:        "basedpyright-langserver",
		command:     []string{"basedpyright-langserver", "--stdio"},
		languages:   []string{"python"},
		section:     "basedpyright",
		rootMarkers: []string{"pyproject.toml", "pyrightconfig.json", "setup.py", "requirements.txt"},
		localPaths:  []string{".venv/bin/basedpyright-langserver", "venv/bin/basedpyright-langserver"},
	},
	{
		name:        "pyright-langserver",
		command:     []string{"pyright-langserver", "--stdio"},
		languages:   []string{"python"},
		section:     "python",
		rootMarkers: []string{"pyproject.toml", "pyrightconfig.json", "setup.py", "requirements.txt"},
		localPaths:  []string{".venv/bin/pyright-langserver", "venv/bin/pyright-langserver"},
	},
	{
		name:        "pylsp",
		command:     []string{"pylsp"},
		languages:   []string{"python"},
		section:     "pylsp",
		rootMarkers: []string{"pyproject.toml", "setup.py", "requirements.txt"},
		localPaths:  []string{".venv/bin/pylsp", "venv/bin/pylsp"},
	},
	{
		name:        "rust-analyzer",
		command:     []string{"rust-analyzer"},
		languages:   []string{"rust"},
		section:     "rust-analyzer",
		rootMarkers: []string{"Cargo.toml"},
	},
	{
		name:        "clangd",
		command:     []string{"clangd"},
		languages:   []string{"c", "cpp"},
		rootMarkers: []string{"compile_commands.json", ".clangd", "CMakeLists.txt"},
	},
	{
		name:        "zls",
		command:     []string{"zls"},
		languages:   []string{"zig"},
		section:     "zls",
		rootMarkers: []string{"build.zig"},
	},
	{
		name:        "lua-language-server",
		command:     []string{"lua-language-server"},
		languages:   []string{"lua"},
		section:     "Lua",
		rootMarkers: []string{".luarc.json", ".luarc.jsonc"},
	},
	{
		name:        "sourcekit-lsp",
		command:     []string{"sourcekit-lsp"},
		languages:   []string{"swift"},
		rootMarkers: []string{"Package.swift"},
	},
	{
		name:       "vscode-html-language-server",
		command:    []string{"vscode-html-language-server", "--stdio"},
		languages:  []string{"html"},
		localPaths: []string{"node_modules/.bin/vscode-html-language-server"},
	},
	{
		name:       "vscode-css-language-server",
		command:    []string{"vscode-css-language-server", "--stdio"},
		languages:  []string{"css"},
		localPaths: []string{"node_modules/.bin/vscode-css-language-server"},
	},
	{
		name:       "vscode-json-language-server",
		command:    []string{"vscode-json-language-server", "--stdio"},
		languages:  []string{"json"},
		localPaths: []string{"node_modules/.bin/vscode-json-language-server"},
	},
	{
		name:       "yaml-language-server",
		command:    []string{"yaml-language-server", "--stdio"},
		languages:  []string{"yaml"},
		section:    "yaml",
		localPaths: []string{"node_modules/.bin/yaml-language-server"},
	},
	{
		name:      "bash-language-server",
		command:   []string{"bash-language-server", "start"},
		languages: []string{"shellscript"},
	},
}

// lspLanguageID maps MyGo's canonical editor.Language name (and file extension
// when needed for JSX/TSX) to a standard LSP languageId.
func lspLanguageID(lang *editor.Language, path string) string {
	if lang == nil {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch lang.Name {
	case "Go":
		return "go"
	case "TypeScript":
		if ext == ".tsx" {
			return "typescriptreact"
		}
		return "typescript"
	case "JavaScript":
		if ext == ".jsx" {
			return "javascriptreact"
		}
		return "javascript"
	case "Python":
		return "python"
	case "Rust":
		return "rust"
	case "C":
		return "c"
	case "C++":
		return "cpp"
	case "C#":
		return "csharp"
	case "Java":
		return "java"
	case "Kotlin":
		return "kotlin"
	case "Scala":
		return "scala"
	case "Swift":
		return "swift"
	case "Dart":
		return "dart"
	case "Shell":
		return "shellscript"
	case "SQL":
		return "sql"
	case "Ruby":
		return "ruby"
	case "Lua":
		return "lua"
	case "PHP":
		return "php"
	case "Zig":
		return "zig"
	case "Dockerfile":
		return "dockerfile"
	case "Makefile":
		return "makefile"
	case "Protobuf":
		return "proto"
	case "GraphQL":
		return "graphql"
	case "Nix":
		return "nix"
	case "JSON":
		return "json"
	case "YAML":
		return "yaml"
	case "TOML":
		return "toml"
	case "CSS":
		return "css"
	case "HTML":
		return "html"
	case "Markdown":
		return "markdown"
	default:
		return strings.ToLower(strings.ReplaceAll(lang.Name, " ", "-"))
	}
}

func lspConfigLanguageKey(langID string) string {
	switch langID {
	case "typescriptreact":
		return "typescript"
	case "javascriptreact":
		return "javascript"
	default:
		return langID
	}
}

func builtinServersForLanguage(langID string) []builtinLSPServer {
	var out []builtinLSPServer
	for _, s := range builtinLSPServers {
		if slices.Contains(s.languages, langID) {
			out = append(out, s)
		}
	}
	return out
}

func (p *preferenceState) lspServersFor(scope int) map[string]settings.LSPServerConfig {
	out := make(map[string]settings.LSPServerConfig)
	apply := func(raw string) {
		parsed, err := settings.ParseLSPServers(raw)
		if err != nil {
			return
		}
		for k, v := range parsed {
			out[k] = v
		}
	}
	apply(p.layers[userScope].Peek()[settings.LSPServers])
	if scope == workspaceScope {
		apply(p.layers[workspaceScope].Peek()[settings.LSPServers])
	}
	return out
}

func (p *preferenceState) lspServerLayer(scope int) map[string]settings.LSPServerConfig {
	parsed, err := settings.ParseLSPServers(p.layers[scope].Peek()[settings.LSPServers])
	if err != nil {
		return map[string]settings.LSPServerConfig{}
	}
	return parsed
}

func lookupLSPServerConfig(configs map[string]settings.LSPServerConfig, langID string) (settings.LSPServerConfig, bool) {
	if cfg, ok := configs[langID]; ok {
		return cfg, true
	}
	if alias := lspConfigLanguageKey(langID); alias != langID {
		if cfg, ok := configs[alias]; ok {
			return cfg, true
		}
	}
	return settings.LSPServerConfig{}, false
}

// lspServerKey uniquely identifies a running language server process so
// compatible languages (e.g., TS/TSX/JS/JSX or C/C++) share one process.
type lspServerKey struct {
	root        string
	program     string
	argsKey     string
	initOptions string
	envKey      string
}

type resolvedLSPServer struct {
	key         lspServerKey
	name        string
	command     []string
	root        string
	env         []string
	initOptions map[string]any
	settings    map[string]any
	section     string
}

// resolveLSPServer finds the best available external LSP server for a document
// using user/workspace overrides first, then auto-detected built-in candidates.
// Safe to call from a background goroutine.
func resolveLSPServer(workspaceRoot, filePath, langID string, configs map[string]settings.LSPServerConfig, env []string) (*resolvedLSPServer, string) {
	if langID == "" {
		return nil, ""
	}
	cfg, hasCfg := lookupLSPServerConfig(configs, langID)
	if hasCfg && cfg.IsDisabled() {
		return nil, ""
	}

	if hasCfg && len(cfg.Command) > 0 {
		root := lspProjectRoot(workspaceRoot, filePath, rootMarkersForLanguage(langID))
		prog, ok := findExecutable(cfg.Command[0], root, workspaceRoot, nil, env)
		if !ok {
			return nil, cfg.Command[0]
		}
		cmd := append([]string{prog}, cfg.Command[1:]...)
		mergedEnv := mergeEnv(env, cfg.Env)
		return buildResolvedServer(filepath.Base(prog), root, cmd, mergedEnv, cfg.InitOptions, cfg.Settings, sectionForProgram(prog, langID)), ""
	}

	candidates := builtinServersForLanguage(langID)
	if len(candidates) == 0 {
		return nil, ""
	}
	for _, cand := range candidates {
		root := lspProjectRoot(workspaceRoot, filePath, cand.rootMarkers)
		prog, ok := findExecutable(cand.command[0], root, workspaceRoot, cand.localPaths, env)
		if !ok {
			continue
		}
		cmd := append([]string{prog}, cand.command[1:]...)
		var extraEnv map[string]string
		var initOpts, srvSettings map[string]any
		if hasCfg {
			extraEnv = cfg.Env
			initOpts = cfg.InitOptions
			srvSettings = cfg.Settings
		}
		mergedEnv := mergeEnv(env, extraEnv)
		return buildResolvedServer(cand.name, root, cmd, mergedEnv, initOpts, srvSettings, cand.section), ""
	}
	return nil, ""
}

func buildResolvedServer(name, root string, cmd, env []string, initOpts, srvSettings map[string]any, section string) *resolvedLSPServer {
	initJSON := ""
	if len(initOpts) > 0 {
		if b, err := json.Marshal(initOpts); err == nil {
			initJSON = string(b)
		}
	}
	argsJSON, _ := json.Marshal(cmd[1:])
	envKey := ""
	if len(env) > 0 {
		// Only include PATH and explicit overrides? Hash full env would be huge;
		// caller passes base login env + small overrides, so keep key stable by
		// sorting PATH + non-empty overrides via envDigest.
		envKey = envPathValue(env)
	}
	return &resolvedLSPServer{
		key: lspServerKey{
			root:        pathutil.Spelling(root),
			program:     pathutil.Spelling(cmd[0]),
			argsKey:     string(argsJSON),
			initOptions: initJSON,
			envKey:      envKey,
		},
		name:        name,
		command:     cmd,
		root:        root,
		env:         env,
		initOptions: initOpts,
		settings:    srvSettings,
		section:     section,
	}
}

func rootMarkersForLanguage(langID string) []string {
	for _, c := range builtinServersForLanguage(langID) {
		if len(c.rootMarkers) > 0 {
			return c.rootMarkers
		}
	}
	return nil
}

func sectionForProgram(program, langID string) string {
	base := strings.TrimSuffix(filepath.Base(program), ".exe")
	for _, c := range builtinLSPServers {
		if c.name == base {
			return c.section
		}
	}
	for _, c := range builtinServersForLanguage(langID) {
		if c.section != "" {
			return c.section
		}
	}
	return ""
}

func lspProjectRoot(workspaceRoot, filePath string, markers []string) string {
	ws := ""
	if workspaceRoot != "" {
		ws = filepath.Clean(workspaceRoot)
	}
	dir := ""
	if filePath != "" {
		dir = filepath.Clean(filepath.Dir(filePath))
	}
	if dir == "" {
		return ws
	}
	if len(markers) > 0 {
		cur := dir
		for {
			for _, marker := range markers {
				if _, err := os.Stat(filepath.Join(cur, marker)); err == nil {
					return cur
				}
			}
			if ws != "" && pathutil.Same(cur, ws) {
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			if ws != "" && !pathInside(parent, ws) {
				break
			}
			cur = parent
		}
	}
	if ws != "" && pathInside(dir, ws) {
		return ws
	}
	return dir
}

func findExecutable(name, projectRoot, workspaceRoot string, localPaths []string, env []string) (string, bool) {
	if name == "" {
		return "", false
	}
	if filepath.IsAbs(name) {
		if isExecutableFile(name) {
			return filepath.Clean(name), true
		}
		return "", false
	}
	if strings.ContainsRune(name, filepath.Separator) || strings.ContainsRune(name, '/') {
		for _, base := range []string{projectRoot, workspaceRoot} {
			if base == "" {
				continue
			}
			cand := filepath.Join(base, filepath.FromSlash(name))
			if isExecutableFile(cand) {
				return filepath.Clean(cand), true
			}
		}
		return "", false
	}
	for _, base := range []string{projectRoot, workspaceRoot} {
		if base == "" {
			continue
		}
		for _, rel := range localPaths {
			cand := filepath.Join(base, filepath.FromSlash(rel))
			if isExecutableFile(cand) {
				return filepath.Clean(cand), true
			}
		}
	}
	pathVal := envPathValue(env)
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, name)
		if isExecutableFile(cand) {
			return filepath.Clean(cand), true
		}
		if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
			for _, ext := range []string{".exe", ".cmd", ".bat"} {
				if isExecutableFile(cand + ext) {
					return filepath.Clean(cand + ext), true
				}
			}
		}
	}
	return "", false
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

var (
	loginEnvOnce sync.Once
	loginEnvVal  []string
)

// loginShellEnv resolves the user's login-shell environment once in the
// background so macOS GUI .app bundles can find Homebrew, Go, Cargo, and Node
// language servers that are not in /usr/bin:/bin.
func loginShellEnv() []string {
	loginEnvOnce.Do(func() {
		loginEnvVal = computeLoginEnv()
	})
	return slices.Clone(loginEnvVal)
}

func computeLoginEnv() []string {
	base := os.Environ()
	if runtime.GOOS == "windows" {
		return base
	}
	envMap := parseEnvSlice(base)
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-lc", "env -0").Output()
	if err == nil && len(out) > 0 {
		for entry := range bytes.SplitSeq(out, []byte{0}) {
			if k, v, ok := strings.Cut(string(entry), "="); ok && k != "" {
				envMap[k] = v
			}
		}
	}
	ensureCommonToolPaths(envMap)
	return formatEnvMap(envMap)
}

func ensureCommonToolPaths(envMap map[string]string) {
	home, _ := os.UserHomeDir()
	var extras []string
	if runtime.GOOS == "darwin" {
		extras = append(extras, "/opt/homebrew/bin", "/usr/local/bin")
	}
	if home != "" {
		extras = append(extras,
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".local", "bin"),
		)
	}
	current := filepath.SplitList(envMap["PATH"])
	seen := make(map[string]bool, len(current))
	for _, p := range current {
		seen[p] = true
	}
	for _, extra := range extras {
		if !seen[extra] {
			if info, err := os.Stat(extra); err == nil && info.IsDir() {
				current = append(current, extra)
				seen[extra] = true
			}
		}
	}
	envMap["PATH"] = strings.Join(current, string(os.PathListSeparator))
}

func mergeEnv(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return slices.Clone(base)
	}
	m := parseEnvSlice(base)
	maps.Copy(m, overrides)
	return formatEnvMap(m)
}

func parseEnvSlice(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}

func formatEnvMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

func envPathValue(env []string) string {
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && strings.EqualFold(k, "PATH") {
			return v
		}
	}
	return os.Getenv("PATH")
}
