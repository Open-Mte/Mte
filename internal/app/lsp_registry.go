package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
)

type lspInstallWay struct {
	via     string   // Package manager / tool name (npm, go, uv, pipx, rustup, cargo, brew, winget).
	command []string // Command to execute in user's home directory.
	os      []string // Supported runtime.GOOS values; empty means all platforms.
}

func (w lspInstallWay) fitsOS(goos string) bool {
	return len(w.os) == 0 || slices.Contains(w.os, goos)
}

func (w lspInstallWay) commandLine() string {
	return strings.Join(w.command, " ")
}

type builtinLSPServer struct {
	name        string
	command     []string
	languages   []string
	section     string
	rootMarkers []string
	localPaths  []string // Relative paths checked under project/workspace root.
	auto        bool     // Participates in automatic primary selection when no command is configured.
	auxiliary   bool     // Runs in parallel alongside the primary server when already installed (e.g. oxlint, ruff).
	versionArgs []string // Safe non-interactive flags for health/version checks in Settings.
	installWays []lspInstallWay
}

// builtinLSPServers lists well-known external language servers that MTE can
// auto-detect when already installed on the user's machine, or offer guided
// terminal installation for. MTE never bundles or silently downloads binaries.
var builtinLSPServers = []builtinLSPServer{
	{
		name:        "gopls",
		command:     []string{"gopls"},
		languages:   []string{"go"},
		section:     "gopls",
		rootMarkers: []string{"go.work", "go.mod"},
		auto:        true,
		versionArgs: []string{"version"},
		installWays: []lspInstallWay{
			{via: "go", command: []string{"go", "install", "golang.org/x/tools/gopls@latest"}},
		},
	},
	{
		name:        tsServerProgram,
		command:     []string{tsServerProgram, "--stdio"},
		languages:   []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
		rootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		localPaths:  []string{"node_modules/.bin/typescript-language-server"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "typescript-language-server"}},
			{via: "pnpm", command: []string{"pnpm", "add", "-g", "typescript-language-server"}},
		},
	},
	{
		name:        "vtsls",
		command:     []string{"vtsls", "--stdio"},
		languages:   []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
		rootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		localPaths:  []string{"node_modules/.bin/vtsls"},
		auto:        true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "@vtsls/language-server"}},
			{via: "pnpm", command: []string{"pnpm", "add", "-g", "@vtsls/language-server"}},
		},
	},
	{
		name:        tsNativeProgram,
		command:     []string{tsNativeProgram, "--lsp", "--stdio"},
		languages:   []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
		rootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		auto:        false, // Selected automatically only when confirmed to be TypeScript 7.
		versionArgs: []string{"--version"},
	},
	{
		name:        "oxlint",
		command:     []string{"oxlint", "--lsp"},
		languages:   []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
		section:     "oxc_language_server",
		rootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		localPaths:  []string{"node_modules/.bin/oxlint"},
		auto:        false,
		auxiliary:   true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "oxlint"}},
			{via: "pnpm", command: []string{"pnpm", "add", "-g", "oxlint"}},
		},
	},
	{
		name:        vueServerProgram,
		command:     []string{vueServerProgram, "--stdio"},
		languages:   []string{"vue"},
		rootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		localPaths:  []string{"node_modules/.bin/vue-language-server"},
		auto:        true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "@vue/language-server"}},
			{via: "pnpm", command: []string{"pnpm", "add", "-g", "@vue/language-server"}},
		},
	},
	{
		name:        "svelteserver",
		command:     []string{"svelteserver", "--stdio"},
		languages:   []string{"svelte"},
		rootMarkers: []string{"package.json", "svelte.config.js", "svelte.config.ts"},
		localPaths:  []string{"node_modules/.bin/svelteserver"},
		auto:        true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "svelte-language-server"}},
			{via: "pnpm", command: []string{"pnpm", "add", "-g", "svelte-language-server"}},
		},
	},
	{
		name:        "basedpyright-langserver",
		command:     []string{"basedpyright-langserver", "--stdio"},
		languages:   []string{"python"},
		section:     "basedpyright",
		rootMarkers: []string{"pyproject.toml", "pyrightconfig.json", "setup.py", "setup.cfg", "Pipfile", "requirements.txt"},
		localPaths:  []string{".venv/bin/basedpyright-langserver", "venv/bin/basedpyright-langserver"},
		auto:        true,
		installWays: []lspInstallWay{
			{via: "uv", command: []string{"uv", "tool", "install", "basedpyright"}},
			{via: "pipx", command: []string{"pipx", "install", "basedpyright"}},
		},
	},
	{
		name:        "pyright-langserver",
		command:     []string{"pyright-langserver", "--stdio"},
		languages:   []string{"python"},
		section:     "python",
		rootMarkers: []string{"pyproject.toml", "pyrightconfig.json", "setup.py", "setup.cfg", "Pipfile", "requirements.txt"},
		localPaths:  []string{".venv/bin/pyright-langserver", "venv/bin/pyright-langserver"},
		auto:        true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "pyright"}},
		},
	},
	{
		name:        "ty",
		command:     []string{"ty", "server"},
		languages:   []string{"python"},
		section:     "ty",
		rootMarkers: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt"},
		localPaths:  []string{".venv/bin/ty", "venv/bin/ty"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "uv", command: []string{"uv", "tool", "install", "ty"}},
		},
	},
	{
		name:        "pylsp",
		command:     []string{"pylsp"},
		languages:   []string{"python"},
		section:     "pylsp",
		rootMarkers: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt"},
		localPaths:  []string{".venv/bin/pylsp", "venv/bin/pylsp"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "uv", command: []string{"uv", "tool", "install", "python-lsp-server"}},
			{via: "pipx", command: []string{"pipx", "install", "python-lsp-server"}},
		},
	},
	{
		name:        "ruff",
		command:     []string{"ruff", "server"},
		languages:   []string{"python"},
		rootMarkers: []string{"pyproject.toml", "ruff.toml", ".ruff.toml"},
		localPaths:  []string{".venv/bin/ruff", "venv/bin/ruff"},
		auto:        false,
		auxiliary:   true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "uv", command: []string{"uv", "tool", "install", "ruff"}},
			{via: "pipx", command: []string{"pipx", "install", "ruff"}},
		},
	},
	{
		name:        "rust-analyzer",
		command:     []string{"rust-analyzer"},
		languages:   []string{"rust"},
		section:     "rust-analyzer",
		rootMarkers: []string{"Cargo.toml", "rust-project.json"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "rustup", command: []string{"rustup", "component", "add", "rust-analyzer"}},
			{via: "brew", command: []string{"brew", "install", "rust-analyzer"}, os: []string{"darwin", "linux"}},
		},
	},
	{
		name:        "clangd",
		command:     []string{"clangd"},
		languages:   []string{"c", "cpp"},
		rootMarkers: []string{"compile_commands.json", "compile_flags.txt", ".clangd", "CMakeLists.txt"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "brew", command: []string{"brew", "install", "llvm"}, os: []string{"darwin", "linux"}},
			{via: "winget", command: []string{"winget", "install", "LLVM.LLVM"}, os: []string{"windows"}},
		},
	},
	{
		name:        "zls",
		command:     []string{"zls"},
		languages:   []string{"zig"},
		section:     "zls",
		rootMarkers: []string{"build.zig"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "brew", command: []string{"brew", "install", "zls"}, os: []string{"darwin", "linux"}},
		},
	},
	{
		name:        "lua-language-server",
		command:     []string{"lua-language-server"},
		languages:   []string{"lua"},
		section:     "Lua",
		rootMarkers: []string{".luarc.json", ".luarc.jsonc"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "brew", command: []string{"brew", "install", "lua-language-server"}, os: []string{"darwin", "linux"}},
			{via: "winget", command: []string{"winget", "install", "LuaLS.lua-language-server"}, os: []string{"windows"}},
		},
	},
	{
		name:        "sourcekit-lsp",
		command:     []string{"sourcekit-lsp"},
		languages:   []string{"swift"},
		rootMarkers: []string{"Package.swift"},
		auto:        true,
	},
	{
		name:       "vscode-html-language-server",
		command:    []string{"vscode-html-language-server", "--stdio"},
		languages:  []string{"html"},
		localPaths: []string{"node_modules/.bin/vscode-html-language-server"},
		auto:       true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "vscode-langservers-extracted"}},
		},
	},
	{
		name:       "vscode-css-language-server",
		command:    []string{"vscode-css-language-server", "--stdio"},
		languages:  []string{"css", "scss", "less"},
		localPaths: []string{"node_modules/.bin/vscode-css-language-server"},
		auto:       true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "vscode-langservers-extracted"}},
		},
	},
	{
		name:       "vscode-json-language-server",
		command:    []string{"vscode-json-language-server", "--stdio"},
		languages:  []string{"json"},
		localPaths: []string{"node_modules/.bin/vscode-json-language-server"},
		auto:       true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "vscode-langservers-extracted"}},
		},
	},
	{
		name:       "yaml-language-server",
		command:    []string{"yaml-language-server", "--stdio"},
		languages:  []string{"yaml"},
		section:    "yaml",
		localPaths: []string{"node_modules/.bin/yaml-language-server"},
		auto:       true,
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "yaml-language-server"}},
		},
	},
	{
		name:        "taplo",
		command:     []string{"taplo", "lsp", "stdio"},
		languages:   []string{"toml"},
		section:     "evenBetterToml",
		rootMarkers: []string{".taplo.toml", "taplo.toml"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "brew", command: []string{"brew", "install", "taplo"}, os: []string{"darwin", "linux"}},
			{via: "cargo", command: []string{"cargo", "install", "--locked", "taplo-cli"}},
		},
	},
	{
		name:        "bash-language-server",
		command:     []string{"bash-language-server", "start"},
		languages:   []string{"shellscript"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "npm", command: []string{"npm", "install", "-g", "bash-language-server"}},
		},
	},
	{
		name:        "texlab",
		command:     []string{"texlab"},
		languages:   []string{"latex"},
		section:     "texlab",
		rootMarkers: []string{".texlabroot", "texlabroot", "Tectonic.toml", ".latexmkrc", "latexmkrc"},
		auto:        true,
		versionArgs: []string{"--version"},
		installWays: []lspInstallWay{
			{via: "brew", command: []string{"brew", "install", "texlab"}, os: []string{"darwin", "linux"}},
			{via: "cargo", command: []string{"cargo", "install", "--locked", "texlab"}},
		},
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
	case "TSX":
		return "typescriptreact"
	case "TypeScript":
		if ext == ".tsx" {
			return "typescriptreact"
		}
		return "typescript"
	case "JSX":
		return "javascriptreact"
	case "JavaScript":
		if ext == ".jsx" {
			return "javascriptreact"
		}
		return "javascript"
	case "Vue":
		return "vue"
	case "Svelte":
		return "svelte"
	case "Astro":
		return "astro"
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
	case "SCSS":
		return "scss"
	case "LESS", "Less":
		return "less"
	case "HTML":
		return "html"
	case "LaTeX":
		return "latex"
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

func builtinAutoServersForLanguage(langID string) []builtinLSPServer {
	var out []builtinLSPServer
	for _, s := range builtinLSPServers {
		if s.auto && slices.Contains(s.languages, langID) {
			out = append(out, s)
		}
	}
	return out
}

func builtinAuxiliaryServersForLanguage(langID string) []builtinLSPServer {
	var out []builtinLSPServer
	for _, s := range builtinLSPServers {
		if s.auxiliary && slices.Contains(s.languages, langID) {
			out = append(out, s)
		}
	}
	return out
}

func builtinServerNamed(name string) (builtinLSPServer, bool) {
	base := strings.TrimSuffix(filepath.Base(name), ".exe")
	for _, s := range builtinLSPServers {
		if s.name == base {
			return s, true
		}
	}
	return builtinLSPServer{}, false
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
	key                 lspServerKey
	name                string
	command             []string
	root                string
	env                 []string
	initOptions         map[string]any
	settings            map[string]any
	section             string
	fromProject         bool // Executable resolved inside project/workspace directory.
	fromWorkspaceConfig bool // Command or options overridden by workspace settings.
	autoSelected        bool // Picked from built-in automatic candidates (eligible for fallback).
}

// approvalRecord encodes root, resolved executable, and arguments so project
// approvals are bound to the exact command line.
func (s *resolvedLSPServer) approvalRecord() string {
	if s == nil {
		return ""
	}
	fields := make([]string, 0, len(s.command)+1)
	fields = append(fields, pathutil.Spelling(s.root))
	for i, arg := range s.command {
		if i == 0 {
			fields = append(fields, pathutil.Spelling(arg))
		} else {
			fields = append(fields, arg)
		}
	}
	if s.key.initOptions != "" {
		fields = append(fields, "init:"+s.key.initOptions)
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

func lspApprovalBelongsToRoot(record, root string) bool {
	if record == "" || root == "" {
		return false
	}
	var fields []string
	if err := json.Unmarshal([]byte(record), &fields); err != nil || len(fields) == 0 {
		return false
	}
	return pathutil.Same(fields[0], root)
}

type lspResolveResult struct {
	server            *resolvedLSPServer
	auxServers        []*resolvedLSPServer
	companion         *resolvedLSPServer
	companionErr      string
	missingCmd        string
	unsupportedReason string
	install           *lspInstallPlan
}

// resolveLSPServer finds the best available external LSP server for a document
// using user/workspace overrides first, then auto-detected built-in candidates.
// Kept as a compatibility wrapper around resolveLSPServerDetailed.
func resolveLSPServer(workspaceRoot, filePath, langID string, configs map[string]settings.LSPServerConfig, env []string) (*resolvedLSPServer, string) {
	res := resolveLSPServerDetailed(workspaceRoot, filePath, langID, configs, nil, env, nil)
	return res.server, res.missingCmd
}

// resolveLSPServerDetailed resolves the language server for a document with
// full support for project trust attribution, TypeScript 5/6 vs 7 selection,
// Vue plugin attachment, failed-candidate fallback, and missing-server install
// planning. Safe to call from a background goroutine.
func resolveLSPServerDetailed(
	workspaceRoot, filePath, langID string,
	configs map[string]settings.LSPServerConfig,
	workspaceConfigs map[string]settings.LSPServerConfig,
	env []string,
	failedPrograms map[string]bool,
) lspResolveResult {
	if langID == "" {
		return lspResolveResult{}
	}
	cfg, hasCfg := lookupLSPServerConfig(configs, langID)
	if hasCfg && cfg.IsDisabled() {
		return lspResolveResult{}
	}
	_, fromWorkspace := lookupLSPServerConfig(workspaceConfigs, langID)

	if hasCfg && len(cfg.Command) > 0 {
		root := lspProjectRootForLanguage(workspaceRoot, filePath, langID, rootMarkersForLanguage(langID))
		prog, fromProject, ok := findExecutableWithOrigin(cfg.Command[0], root, workspaceRoot, nil, env)
		if !ok {
			plan := resolveLSPInstallPlan(root, langID, cfg.Command[0], env)
			return lspResolveResult{missingCmd: cfg.Command[0], install: plan}
		}
		cmd := append([]string{prog}, cfg.Command[1:]...)
		mergedEnv := mergeEnv(env, cfg.Env)
		initOpts := cfg.InitOptions
		if len(initOpts) == 0 && strings.TrimSuffix(filepath.Base(prog), ".exe") == tsServerProgram {
			initOpts = vueTypeScriptInitOptions(root, workspaceRoot, mergedEnv)
		}
		srv := buildResolvedServer(filepath.Base(prog), root, cmd, mergedEnv, initOpts, cfg.Settings, sectionForProgram(prog, langID))
		srv.fromProject = fromProject
		srv.fromWorkspaceConfig = fromWorkspace
		srv.autoSelected = false
		res := lspResolveResult{
			server:     srv,
			auxServers: resolveAuxiliaryLSPServers(workspaceRoot, filePath, langID, cfg, hasCfg, fromWorkspace, mergedEnv, &srv.key, failedPrograms),
		}
		if langID == "vue" && strings.TrimSuffix(filepath.Base(prog), ".exe") == vueServerProgram {
			res.companion, res.companionErr = resolveVueCompanionTSServer(root, workspaceRoot, prog, mergedEnv)
		}
		return res
	}

	autoCandidates := builtinAutoServersForLanguage(langID)
	if len(autoCandidates) == 0 {
		return lspResolveResult{}
	}

	var extraEnv map[string]string
	var initOpts, srvSettings map[string]any
	if hasCfg {
		extraEnv = cfg.Env
		initOpts = cfg.InitOptions
		srvSettings = cfg.Settings
	}
	mergedEnv := mergeEnv(env, extraEnv)

	var (
		skippedTSServer bool
		firstFailed     *resolvedLSPServer
		primaryRoot     string
	)

	for _, cand := range autoCandidates {
		root := lspProjectRootForLanguage(workspaceRoot, filePath, langID, cand.rootMarkers)
		if primaryRoot == "" {
			primaryRoot = root
		}
		prog, fromProject, ok := findExecutableWithOrigin(cand.command[0], root, workspaceRoot, cand.localPaths, mergedEnv)
		if !ok {
			continue
		}
		if cand.name == tsServerProgram && !tsServerUsable(root, prog) {
			skippedTSServer = true
			continue
		}
		cmd := append([]string{prog}, cand.command[1:]...)
		candInitOpts := initOpts
		if len(candInitOpts) == 0 && cand.name == tsServerProgram {
			candInitOpts = vueTypeScriptInitOptions(root, workspaceRoot, mergedEnv)
		}
		srv := buildResolvedServer(cand.name, root, cmd, mergedEnv, candInitOpts, srvSettings, cand.section)
		srv.fromProject = fromProject
		srv.fromWorkspaceConfig = fromWorkspace
		srv.autoSelected = true
		if failedPrograms[pathutil.Spelling(prog)] {
			if firstFailed == nil {
				firstFailed = srv
			}
			continue
		}
		res := lspResolveResult{
			server:     srv,
			auxServers: resolveAuxiliaryLSPServers(workspaceRoot, filePath, langID, cfg, hasCfg, fromWorkspace, mergedEnv, &srv.key, failedPrograms),
		}
		if cand.name == vueServerProgram {
			res.companion, res.companionErr = resolveVueCompanionTSServer(root, workspaceRoot, prog, mergedEnv)
		}
		return res
	}

	// Fall back to TypeScript 7's native `tsc --lsp --stdio` when applicable.
	if isTypeScriptLanguageID(langID) {
		root := primaryRoot
		if root == "" {
			root = lspProjectRootForLanguage(workspaceRoot, filePath, langID, rootMarkersForLanguage(langID))
		}
		if prog, fromProject, ok := findNativeTypeScript7(root, workspaceRoot, mergedEnv); ok {
			cmd := []string{prog, "--lsp", "--stdio"}
			srv := buildResolvedServer(tsNativeProgram, root, cmd, mergedEnv, initOpts, srvSettings, "")
			srv.fromProject = fromProject
			srv.fromWorkspaceConfig = fromWorkspace
			srv.autoSelected = true
			if !failedPrograms[pathutil.Spelling(prog)] {
				return lspResolveResult{
					server:     srv,
					auxServers: resolveAuxiliaryLSPServers(workspaceRoot, filePath, langID, cfg, hasCfg, fromWorkspace, mergedEnv, &srv.key, failedPrograms),
				}
			}
			if firstFailed == nil {
				firstFailed = srv
			}
		}
	}

	if firstFailed != nil {
		return lspResolveResult{server: firstFailed}
	}

	if primaryRoot == "" {
		primaryRoot = lspProjectRootForLanguage(workspaceRoot, filePath, langID, rootMarkersForLanguage(langID))
	}
	aux := resolveAuxiliaryLSPServers(workspaceRoot, filePath, langID, cfg, hasCfg, fromWorkspace, mergedEnv, nil, failedPrograms)
	if skippedTSServer {
		return lspResolveResult{
			auxServers:        aux,
			unsupportedReason: loc.LspTypescriptNoTsserver(),
			install:           resolveLSPInstallPlan(primaryRoot, langID, "", mergedEnv),
		}
	}
	return lspResolveResult{
		auxServers: aux,
		install:    resolveLSPInstallPlan(primaryRoot, langID, "", mergedEnv),
	}
}

// resolveAuxiliaryLSPServers finds secondary servers that run in parallel with
// the primary language server for the same document (such as oxlint alongside
// typescript-language-server, ruff alongside pyright/basedpyright, or user
// ExtraCommands). Missing auxiliary servers do not trigger install prompts.
func resolveAuxiliaryLSPServers(
	workspaceRoot, filePath, langID string,
	cfg settings.LSPServerConfig,
	hasCfg, fromWorkspace bool,
	env []string,
	primaryKey *lspServerKey,
	failedPrograms map[string]bool,
) []*resolvedLSPServer {
	var out []*resolvedLSPServer
	seen := make(map[lspServerKey]bool)
	if primaryKey != nil {
		seen[*primaryKey] = true
	}

	// User/workspace configured extra parallel commands.
	if hasCfg && len(cfg.ExtraCommands) > 0 {
		root := lspProjectRootForLanguage(workspaceRoot, filePath, langID, rootMarkersForLanguage(langID))
		for _, rawCmd := range cfg.ExtraCommands {
			if len(rawCmd) == 0 {
				continue
			}
			prog, fromProject, ok := findExecutableWithOrigin(rawCmd[0], root, workspaceRoot, nil, env)
			if !ok || failedPrograms[pathutil.Spelling(prog)] {
				continue
			}
			cmd := append([]string{prog}, rawCmd[1:]...)
			srv := buildResolvedServer(filepath.Base(prog), root, cmd, env, nil, cfg.Settings, sectionForProgram(prog, langID))
			srv.fromProject = fromProject
			srv.fromWorkspaceConfig = fromWorkspace
			srv.autoSelected = false
			if !seen[srv.key] {
				seen[srv.key] = true
				out = append(out, srv)
			}
		}
	}

	// Built-in auxiliary linter/formatter servers (oxlint, ruff) auto-attach when installed.
	for _, aux := range builtinAuxiliaryServersForLanguage(langID) {
		root := lspProjectRootForLanguage(workspaceRoot, filePath, langID, aux.rootMarkers)
		prog, fromProject, ok := findExecutableWithOrigin(aux.command[0], root, workspaceRoot, aux.localPaths, env)
		if !ok || failedPrograms[pathutil.Spelling(prog)] {
			continue
		}
		cmd := append([]string{prog}, aux.command[1:]...)
		var srvSettings map[string]any
		if hasCfg {
			srvSettings = cfg.Settings
		}
		srv := buildResolvedServer(aux.name, root, cmd, env, nil, srvSettings, aux.section)
		srv.fromProject = fromProject
		srv.fromWorkspaceConfig = fromWorkspace
		srv.autoSelected = true
		if !seen[srv.key] {
			seen[srv.key] = true
			out = append(out, srv)
		}
	}
	return out
}

func isTypeScriptLanguageID(langID string) bool {
	switch langID {
	case "typescript", "typescriptreact", "javascript", "javascriptreact":
		return true
	default:
		return false
	}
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

var lspRepoMarkers = []string{".git", ".hg", ".jj"}

// lspProjectRoot resolves the project root using default outermost/nearest
// workspace marker discovery (kept for compatibility with existing callers).
func lspProjectRoot(workspaceRoot, filePath string, markers []string) string {
	return lspProjectRootForLanguage(workspaceRoot, filePath, "", markers)
}

// lspProjectRootForLanguage walks upward from filePath up to workspaceRoot (or
// the nearest VCS root when opened outside a workspace, stopping below the
// user's home directory) and selects the best project root for langID:
//   - Rust: nearest Cargo workspace that does not exclude this crate, else nearest Cargo.toml.
//   - Go: nearest go.work, else outermost go.mod within the search bound.
//   - Other languages: outermost marker directory within the search bound so monorepos share one server.
func lspProjectRootForLanguage(workspaceRoot, filePath, langID string, markers []string) string {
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
	home, _ := os.UserHomeDir()
	inHomeOrAbove := func(d string) bool {
		if home == "" {
			return false
		}
		if ws != "" && pathutil.Same(d, ws) {
			return false
		}
		return pathInside(home, d)
	}

	bound := ""
	if ws != "" && pathInside(dir, ws) {
		bound = ws
	} else {
		cur := dir
		for !inHomeOrAbove(cur) {
			if dirHasAnyMarker(cur, lspRepoMarkers) {
				bound = cur
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	var marked []string
	if len(markers) > 0 {
		cur := dir
		for !inHomeOrAbove(cur) {
			if dirHasAnyMarker(cur, markers) {
				marked = append(marked, cur)
			}
			if bound != "" && pathutil.Same(cur, bound) {
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			if bound != "" && !pathInside(parent, bound) {
				break
			}
			cur = parent
		}
	}

	if chosen := chooseLSPProjectRoot(langID, marked); chosen != "" {
		return chosen
	}
	if bound != "" {
		return bound
	}
	return dir
}

func chooseLSPProjectRoot(langID string, marked []string) string {
	if len(marked) == 0 {
		return ""
	}
	switch langID {
	case "rust":
		pkg := marked[0]
		for _, dir := range marked {
			excluded, ok := cargoWorkspaceExcludes(dir)
			if !ok {
				continue
			}
			rel, err := filepath.Rel(dir, pkg)
			if err != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			isExcluded := false
			for _, ex := range excluded {
				ex = strings.TrimSuffix(filepath.ToSlash(strings.TrimSpace(ex)), "/")
				if ex == "" {
					continue
				}
				if rel == ex || strings.HasPrefix(rel, ex+"/") {
					isExcluded = true
					break
				}
			}
			if !isExcluded {
				return dir
			}
		}
		return pkg
	case "go":
		for _, dir := range marked {
			if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
				return dir
			}
		}
		return marked[len(marked)-1]
	default:
		return marked[len(marked)-1]
	}
}

func cargoWorkspaceExcludes(dir string) ([]string, bool) {
	path := filepath.Join(dir, "Cargo.toml")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > 1<<20 {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	isWorkspace := false
	inWorkspaceTable := false
	var excludes []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inWorkspaceTable = line == "[workspace]"
			if inWorkspaceTable || strings.HasPrefix(line, "[workspace.") {
				isWorkspace = true
			}
			continue
		}
		if inWorkspaceTable && strings.HasPrefix(line, "exclude") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "exclude"))
			if strings.HasPrefix(rest, "=") {
				arr := strings.TrimSpace(strings.TrimPrefix(rest, "="))
				if strings.HasPrefix(arr, "[") && strings.HasSuffix(arr, "]") {
					inner := arr[1 : len(arr)-1]
					for item := range strings.SplitSeq(inner, ",") {
						item = strings.TrimSpace(item)
						if unq, err := strconv.Unquote(item); err == nil {
							excludes = append(excludes, unq)
						} else if trimmed := strings.Trim(item, `'"`); trimmed != "" {
							excludes = append(excludes, trimmed)
						}
					}
				}
			}
		}
	}
	return excludes, isWorkspace
}

func dirHasAnyMarker(dir string, markers []string) bool {
	for _, marker := range markers {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

func findExecutable(name, projectRoot, workspaceRoot string, localPaths []string, env []string) (string, bool) {
	prog, _, ok := findExecutableWithOrigin(name, projectRoot, workspaceRoot, localPaths, env)
	return prog, ok
}

// findExecutableWithOrigin locates name and reports whether the resolved binary
// lives inside the project/workspace directory (fromProject = true) so the
// trust policy can gate executing project-local binaries.
func findExecutableWithOrigin(name, projectRoot, workspaceRoot string, localPaths []string, env []string) (string, bool, bool) {
	if name == "" {
		return "", false, false
	}
	if strings.HasPrefix(name, "~/") || strings.HasPrefix(name, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			name = filepath.Join(home, name[2:])
		}
	}
	if filepath.IsAbs(name) {
		if isExecutableFile(name) {
			cleaned := filepath.Clean(name)
			fromProj := isInsideProjectRoots(cleaned, projectRoot, workspaceRoot)
			return cleaned, fromProj, true
		}
		return "", false, false
	}
	if strings.ContainsRune(name, filepath.Separator) || strings.ContainsRune(name, '/') {
		for _, base := range []string{projectRoot, workspaceRoot} {
			if base == "" {
				continue
			}
			cand := filepath.Join(base, filepath.FromSlash(name))
			if isExecutableFile(cand) {
				return filepath.Clean(cand), true, true
			}
		}
		return "", false, false
	}
	// Prefer global PATH executables first when available so opening an
	// untrusted repo with a local node_modules/.bin does not unnecessarily
	// require project-binary approval when a global server is installed; fall
	// back to project-local binaries (marked fromProject=true) when not in PATH.
	if prog, ok := findExecutableInPath(name, env); ok {
		return prog, isInsideProjectRoots(prog, projectRoot, workspaceRoot), true
	}
	for _, base := range []string{projectRoot, workspaceRoot} {
		if base == "" {
			continue
		}
		for _, rel := range localPaths {
			cand := filepath.Join(base, filepath.FromSlash(rel))
			if prog, ok := findExecutableCandidate(cand); ok {
				return prog, true, true
			}
		}
	}
	return "", false, false
}

func isInsideProjectRoots(path, projectRoot, workspaceRoot string) bool {
	if projectRoot != "" && pathInside(path, projectRoot) {
		return true
	}
	if workspaceRoot != "" && pathInside(path, workspaceRoot) {
		return true
	}
	return false
}

func findExecutableInPath(name string, env []string) (string, bool) {
	pathVal := envPathValue(env)
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		if prog, ok := findExecutableInDir(dir, name); ok {
			return prog, true
		}
	}
	return "", false
}

func findExecutableInDir(dir, name string) (string, bool) {
	if dir == "" || name == "" {
		return "", false
	}
	return findExecutableCandidate(filepath.Join(dir, name))
}

func findExecutableCandidate(cand string) (string, bool) {
	if isExecutableFile(cand) {
		return filepath.Clean(cand), true
	}
	if runtime.GOOS == "windows" && filepath.Ext(cand) == "" {
		for _, ext := range []string{".exe", ".cmd", ".bat"} {
			if isExecutableFile(cand + ext) {
				return filepath.Clean(cand + ext), true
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
	loginEnvMu     sync.RWMutex
	loginEnvLoaded bool
	loginEnvVal    []string
)

// loginShellEnv resolves the user's login-shell environment in the background
// so macOS GUI .app bundles can find Homebrew, Go, Cargo, and Node language
// servers that are not in /usr/bin:/bin.
func loginShellEnv() []string {
	loginEnvMu.RLock()
	if loginEnvLoaded {
		cloned := slices.Clone(loginEnvVal)
		loginEnvMu.RUnlock()
		return cloned
	}
	loginEnvMu.RUnlock()

	computed := computeLoginEnv()
	loginEnvMu.Lock()
	loginEnvVal = computed
	loginEnvLoaded = true
	cloned := slices.Clone(loginEnvVal)
	loginEnvMu.Unlock()
	return cloned
}

// resetLoginShellEnv clears the cached login environment so newly installed
// language servers or updated PATH directories are discovered immediately.
func resetLoginShellEnv() {
	loginEnvMu.Lock()
	loginEnvLoaded = false
	loginEnvVal = nil
	loginEnvMu.Unlock()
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
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".fnm", "aliases", "default", "bin"),
			filepath.Join(home, ".asdf", "shims"),
			filepath.Join(home, ".local", "share", "mise", "shims"),
			filepath.Join(home, ".pyenv", "shims"),
			filepath.Join(home, ".local", "share", "pnpm"),
		)
		if runtime.GOOS == "darwin" {
			extras = append(extras, filepath.Join(home, "Library", "pnpm"))
		}
		if nvmBin := latestNVMNodeBin(home); nvmBin != "" {
			extras = append(extras, nvmBin)
		}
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

// latestNVMNodeBin finds the default or newest installed Node bin directory
// under ~/.nvm/versions/node so GUI-launched macOS apps still find global npm
// language servers when nvm is initialized only in ~/.zshrc.
func latestNVMNodeBin(home string) string {
	nvmDir := filepath.Join(home, ".nvm")
	versionsDir := filepath.Join(nvmDir, "versions", "node")
	entries, err := os.ReadDir(versionsDir)
	if err != nil || len(entries) == 0 {
		return ""
	}
	// Check ~/.nvm/alias/default first.
	if raw, err := os.ReadFile(filepath.Join(nvmDir, "alias", "default")); err == nil {
		alias := strings.TrimSpace(string(raw))
		if alias != "" {
			if !strings.HasPrefix(alias, "v") && alias[0] >= '0' && alias[0] <= '9' {
				alias = "v" + alias
			}
			bestMatch := ""
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				name := e.Name()
				if name == alias || strings.HasPrefix(name, alias+".") {
					if bestMatch == "" || compareSemverDir(name, bestMatch) > 0 {
						bestMatch = name
					}
				}
			}
			if bestMatch != "" {
				cand := filepath.Join(versionsDir, bestMatch, "bin")
				if info, err := os.Stat(cand); err == nil && info.IsDir() {
					return cand
				}
			}
		}
	}
	best := ""
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		cand := filepath.Join(versionsDir, name, "bin")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			if best == "" || compareSemverDir(name, best) > 0 {
				best = name
			}
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(versionsDir, best, "bin")
}

func compareSemverDir(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range max(len(pa), len(pb)) {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if c := cmp.Compare(va, vb); c != 0 {
			return c
		}
	}
	return strings.Compare(a, b)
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
