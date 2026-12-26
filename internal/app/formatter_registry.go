package app

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"mte/internal/pathutil"
	"mte/internal/settings"
)

type formatterPlanKind uint8

const (
	formatPlanNone formatterPlanKind = iota
	formatPlanDisabled
	formatPlanLSP
	formatPlanExternal
	formatPlanError
)

type formatterSource uint8

const (
	formatSourceNone formatterSource = iota
	formatSourceCommand
	formatSourceProjectConfig
	formatSourceLSP
	formatSourceAutoDetect
)

type builtinFormatter struct {
	name           string
	command        []string // Command template supporting {file}, {relfile}, {dir}, {root}, {ext}, {tabSize}.
	languages      []string
	configMarkers  []string // Project config files that indicate this formatter is configured for the project.
	packageJSONKey string   // Optional key in package.json (e.g. "prettier").
	pyprojectMark  string   // Optional section substring in pyproject.toml (e.g. "[tool.ruff]").
	localPaths     []string // Project-local executable candidates relative to root.
	rootMarkers    []string
}

var builtinFormatters = []builtinFormatter{
	{
		name:      "biome",
		command:   []string{"biome", "format", "--stdin-file-path", "{file}"},
		languages: []string{"typescript", "typescriptreact", "javascript", "javascriptreact", "json", "css", "html", "graphql"},
		configMarkers: []string{
			"biome.json", "biome.jsonc",
		},
		localPaths:  []string{"node_modules/.bin/biome"},
		rootMarkers: []string{"biome.json", "biome.jsonc", "package.json"},
	},
	{
		name:      "oxfmt",
		command:   []string{"oxfmt", "--stdin-filepath", "{file}"},
		languages: []string{"typescript", "typescriptreact", "javascript", "javascriptreact", "vue", "html", "css", "scss", "less", "json", "yaml", "markdown", "graphql"},
		configMarkers: []string{
			".oxfmtrc.json", ".oxfmtrc.jsonc",
			"oxfmt.config.ts", "oxfmt.config.mts", "oxfmt.config.cts",
			"oxfmt.config.js", "oxfmt.config.mjs", "oxfmt.config.cjs",
		},
		localPaths:  []string{"node_modules/.bin/oxfmt"},
		rootMarkers: []string{".oxfmtrc.json", ".oxfmtrc.jsonc", "package.json"},
	},
	{
		name:      "prettier",
		command:   []string{"prettier", "--stdin-filepath", "{file}"},
		languages: []string{"typescript", "typescriptreact", "javascript", "javascriptreact", "vue", "svelte", "html", "css", "scss", "less", "json", "yaml", "markdown", "graphql"},
		configMarkers: []string{
			".prettierrc", ".prettierrc.json", ".prettierrc.yml", ".prettierrc.yaml",
			".prettierrc.json5", ".prettierrc.js", ".prettierrc.cjs", ".prettierrc.mjs",
			".prettierrc.ts", ".prettierrc.cts", ".prettierrc.mts",
			".prettierrc.toml", "prettier.config.js", "prettier.config.cjs",
			"prettier.config.mjs", "prettier.config.ts", "prettier.config.cts", "prettier.config.mts",
		},
		packageJSONKey: "prettier",
		localPaths:     []string{"node_modules/.bin/prettier"},
		rootMarkers:    []string{"package.json"},
	},
	{
		name:      "dprint",
		command:   []string{"dprint", "fmt", "--stdin", "{file}"},
		languages: []string{"typescript", "typescriptreact", "javascript", "javascriptreact", "json", "markdown", "toml", "css", "html"},
		configMarkers: []string{
			"dprint.json", ".dprint.json", "dprint.jsonc", ".dprint.jsonc",
		},
		localPaths:  []string{"node_modules/.bin/dprint"},
		rootMarkers: []string{"dprint.json", ".dprint.json", "dprint.jsonc", "package.json"},
	},
	{
		name:        "goimports",
		command:     []string{"goimports"},
		languages:   []string{"go"},
		rootMarkers: []string{"go.work", "go.mod"},
	},
	{
		name:        "gofmt",
		command:     []string{"gofmt"},
		languages:   []string{"go"},
		rootMarkers: []string{"go.work", "go.mod"},
	},
	{
		name:          "rustfmt",
		command:       []string{"rustfmt"},
		languages:     []string{"rust"},
		configMarkers: []string{"rustfmt.toml", ".rustfmt.toml"},
		rootMarkers:   []string{"Cargo.toml", "rustfmt.toml", ".rustfmt.toml"},
	},
	{
		name:          "ruff",
		command:       []string{"ruff", "format", "--stdin-filename", "{file}", "-"},
		languages:     []string{"python"},
		configMarkers: []string{"ruff.toml", ".ruff.toml"},
		pyprojectMark: "[tool.ruff]",
		localPaths:    []string{".venv/bin/ruff", "venv/bin/ruff"},
		rootMarkers:   []string{"ruff.toml", ".ruff.toml", "pyproject.toml"},
	},
	{
		name:          "black",
		command:       []string{"black", "-q", "--stdin-filename", "{file}", "-"},
		languages:     []string{"python"},
		pyprojectMark: "[tool.black]",
		localPaths:    []string{".venv/bin/black", "venv/bin/black"},
		rootMarkers:   []string{"pyproject.toml"},
	},
	{
		name:          "clang-format",
		command:       []string{"clang-format", "--assume-filename={file}"},
		languages:     []string{"c", "cpp"},
		configMarkers: []string{".clang-format", "_clang-format"},
		rootMarkers:   []string{".clang-format", "_clang-format", "CMakeLists.txt", "compile_commands.json"},
	},
	{
		name:          "stylua",
		command:       []string{"stylua", "--stdin-filepath", "{file}", "-"},
		languages:     []string{"lua"},
		configMarkers: []string{"stylua.toml", ".stylua.toml"},
		rootMarkers:   []string{"stylua.toml", ".stylua.toml"},
	},
	{
		name:        "zig",
		command:     []string{"zig", "fmt", "--stdin"},
		languages:   []string{"zig"},
		rootMarkers: []string{"build.zig"},
	},
	{
		name:          "taplo",
		command:       []string{"taplo", "fmt", "--stdin-filepath", "{file}", "-"},
		languages:     []string{"toml"},
		configMarkers: []string{"taplo.toml", ".taplo.toml"},
		rootMarkers:   []string{"taplo.toml", ".taplo.toml"},
	},
	{
		name:        "shfmt",
		command:     []string{"shfmt", "-filename", "{file}"},
		languages:   []string{"shellscript"},
		rootMarkers: []string{".editorconfig"},
	},
	{
		name:          "swift-format",
		command:       []string{"swift-format", "format", "--assume-filename", "{file}"},
		languages:     []string{"swift"},
		configMarkers: []string{".swift-format"},
		rootMarkers:   []string{"Package.swift", ".swift-format"},
	},
}

// formatPlan describes the resolved formatting action for a single document.
type formatPlan struct {
	kind                formatterPlanKind
	source              formatterSource
	toolName            string
	program             string   // Resolved executable path.
	args                []string // Expanded argv passed to exec.CommandContext.
	templateArgs        []string // Unexpanded argv template used for approval binding.
	rawCommand          string   // Original command template for display.
	workDir             string
	root                string
	configFile          string // Detected project config file, if any.
	fromProject         bool   // Executable resolved inside project/workspace directory.
	fromWorkspaceConfig bool   // Command came from workspace settings.
	executableConfig    bool   // Project config file or tool may execute workspace scripts/plugins.
	lspServerName       string
	errText             string
}

// requiresApproval reports whether executing this plan needs explicit user
// authorization under the default (untrusted workspace) security boundary.
func (p *formatPlan) requiresApproval() bool {
	return p.requiresApprovalFor(false)
}

// requiresApprovalFor reports whether executing this plan needs explicit user
// authorization given whether the workspace is trusted.
//
//   - Project-local binaries and workspace-defined commands always require
//     explicit approval bound to the command template.
//   - In an untrusted workspace, any formatter that loads executable project
//     config files or workspace plugins (such as prettier, oxfmt, dprint,
//     biome, or JS/TS config scripts) also requires explicit approval even when
//     the binary itself comes from global PATH.
func (p *formatPlan) requiresApprovalFor(workspaceTrusted bool) bool {
	if p == nil || p.kind != formatPlanExternal {
		return false
	}
	if p.fromProject || p.fromWorkspaceConfig {
		return true
	}
	if !workspaceTrusted && (p.executableConfig || formatterMayLoadWorkspaceCode(p.toolName)) {
		return true
	}
	return false
}

func isExecutableFormatterConfigFile(path string) bool {
	if path == "" {
		return false
	}
	if strings.EqualFold(filepath.Base(path), "package.json") {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		return true
	default:
		return false
	}
}

// stripExecutableExt removes common Windows executable wrapper extensions
// (.exe, .cmd, .bat, .com, .ps1) case-insensitively so tool matching works
// identically on Windows, Linux, and macOS.
func stripExecutableExt(name string) string {
	base := filepath.Base(name)
	lower := strings.ToLower(base)
	for _, ext := range []string{".exe", ".cmd", ".bat", ".com", ".ps1"} {
		if strings.HasSuffix(lower, ext) {
			return base[:len(base)-len(ext)]
		}
	}
	return base
}

// formatterMayLoadWorkspaceCode reports whether toolName automatically discovers
// and executes workspace JS/TS config scripts or plugin modules (including via
// JSON/YAML/TOML "plugins" arrays) when invoked inside a project directory.
func formatterMayLoadWorkspaceCode(toolName string) bool {
	switch strings.ToLower(stripExecutableExt(toolName)) {
	case "prettier", "oxfmt", "dprint", "biome",
		"eslint", "eslint_d", "stylelint",
		"deno", "bun", "npx", "pnpm", "yarn", "node":
		return true
	default:
		return false
	}
}

// approvalRecord uniquely binds approval to (root, executable, unexpanded args,
// optional configFile) so approving a project formatter once authorizes it
// across all files in that project while re-prompting if the binary, flags, or
// config file changes.
func (p *formatPlan) approvalRecord() string {
	if p == nil || p.program == "" {
		return ""
	}
	fields := make([]string, 0, len(p.templateArgs)+3)
	fields = append(fields, pathutil.Spelling(p.root))
	fields = append(fields, pathutil.Spelling(p.program))
	fields = append(fields, p.templateArgs...)
	if p.configFile != "" {
		fields = append(fields, "config:"+pathutil.Spelling(p.configFile))
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

func (p *formatPlan) displayCommand() string {
	if p == nil {
		return ""
	}
	if p.rawCommand != "" {
		return p.rawCommand
	}
	parts := append([]string{p.program}, p.templateArgs...)
	return settings.JoinCommandArgs(parts)
}

type formatResolveInput struct {
	workspaceRoot string
	filePath      string
	langID        string
	tabSize       int
	userCfg       settings.FormatConfig
	wsCfg         settings.FormatConfig
	lspReady      bool
	lspServerName string
	env           []string
}

// resolveFormatPlan determines how a document should be formatted following the
// priority sequence:
//  1. Explicit configured command (format.commands[lang]) -> external tool / "lsp" / "off"
//  2. Project-configured formatter (detected config file + available tool) -> external tool (bypasses LSP)
//  3. Ready LSP server with Formatting capability -> LSP textDocument/formatting
//  4. Auto-detected global/local external formatter tool -> external tool
//
// Safe to run off the UI thread.
func resolveFormatPlan(in formatResolveInput) formatPlan {
	if in.langID == "" {
		return formatPlan{kind: formatPlanNone}
	}
	merged := settings.MergeFormatConfigs(in.userCfg, in.wsCfg)
	rawCmd, hasCmd := lookupFormatCommand(merged.Commands, in.langID)
	_, fromWorkspace := lookupFormatCommand(in.wsCfg.Commands, in.langID)

	root := formatProjectRoot(in.workspaceRoot, in.filePath, in.langID)
	workDir := formatWorkDir(root, in.filePath)

	// 1. Explicit command configured in format.commands.
	if hasCmd {
		trimmed := strings.TrimSpace(rawCmd)
		switch strings.ToLower(trimmed) {
		case "off", "none", "disabled":
			return formatPlan{kind: formatPlanDisabled, source: formatSourceCommand}
		case "lsp":
			if in.lspReady {
				return formatPlan{
					kind:          formatPlanLSP,
					source:        formatSourceLSP,
					toolName:      in.lspServerName,
					lspServerName: in.lspServerName,
				}
			}
			return formatPlan{kind: formatPlanNone, source: formatSourceLSP}
		}
		tokens, err := settings.SplitCommandArgs(trimmed)
		if err != nil || len(tokens) == 0 {
			msg := "invalid format command"
			if err != nil {
				msg = err.Error()
			}
			return formatPlan{kind: formatPlanError, source: formatSourceCommand, rawCommand: trimmed, errText: msg}
		}
		localPaths := localPathsForFormatterProgram(tokens[0], in.langID)
		prog, fromProject, ok := findFormatterExecutable(tokens[0], root, in.workspaceRoot, localPaths, in.env, fromWorkspace)
		if !ok {
			return formatPlan{
				kind:                formatPlanError,
				source:              formatSourceCommand,
				toolName:            filepath.Base(tokens[0]),
				rawCommand:          trimmed,
				root:                root,
				fromWorkspaceConfig: fromWorkspace,
				errText:             tokens[0],
			}
		}
		tmplArgs := slices.Clone(tokens[1:])
		args := expandFormatArgs(tmplArgs, in.filePath, root, in.tabSize)
		return formatPlan{
			kind:                formatPlanExternal,
			source:              formatSourceCommand,
			toolName:            stripExecutableExt(prog),
			program:             prog,
			args:                args,
			templateArgs:        tmplArgs,
			rawCommand:          trimmed,
			workDir:             workDir,
			root:                root,
			fromProject:         fromProject,
			fromWorkspaceConfig: fromWorkspace,
		}
	}

	candidates := builtinFormattersForLanguage(in.langID)

	// 2. Project-configured formatter (config marker present + tool available).
	for _, cand := range candidates {
		cfgFile := findFormatterConfigFile(in.workspaceRoot, in.filePath, cand)
		if cfgFile == "" {
			continue
		}
		candRoot := filepath.Dir(cfgFile)
		if in.workspaceRoot != "" && !pathInside(candRoot, in.workspaceRoot) {
			candRoot = root
		}
		prog, fromProject, ok := findFormatterExecutable(cand.command[0], candRoot, in.workspaceRoot, cand.localPaths, in.env, true)
		if !ok {
			continue
		}
		tmplArgs := slices.Clone(cand.command[1:])
		args := expandFormatArgs(tmplArgs, in.filePath, candRoot, in.tabSize)
		return formatPlan{
			kind:             formatPlanExternal,
			source:           formatSourceProjectConfig,
			toolName:         cand.name,
			program:          prog,
			args:             args,
			templateArgs:     tmplArgs,
			rawCommand:       settings.JoinCommandArgs(cand.command),
			workDir:          formatWorkDir(candRoot, in.filePath),
			root:             candRoot,
			configFile:       cfgFile,
			fromProject:      fromProject,
			executableConfig: isExecutableFormatterConfigFile(cfgFile) || formatterMayLoadWorkspaceCode(cand.name),
		}
	}

	// 3. No explicit external command or project tool, but LSP supports formatting.
	if in.lspReady {
		return formatPlan{
			kind:          formatPlanLSP,
			source:        formatSourceLSP,
			toolName:      in.lspServerName,
			lspServerName: in.lspServerName,
		}
	}

	// 4. Fallback: auto-detect installed external formatter for this language.
	for _, cand := range candidates {
		candRoot := lspProjectRootForLanguage(in.workspaceRoot, in.filePath, in.langID, cand.rootMarkers)
		if candRoot == "" {
			candRoot = root
		}
		prog, fromProject, ok := findFormatterExecutable(cand.command[0], candRoot, in.workspaceRoot, cand.localPaths, in.env, true)
		if !ok {
			continue
		}
		tmplArgs := slices.Clone(cand.command[1:])
		args := expandFormatArgs(tmplArgs, in.filePath, candRoot, in.tabSize)
		return formatPlan{
			kind:             formatPlanExternal,
			source:           formatSourceAutoDetect,
			toolName:         cand.name,
			program:          prog,
			args:             args,
			templateArgs:     tmplArgs,
			rawCommand:       settings.JoinCommandArgs(cand.command),
			workDir:          formatWorkDir(candRoot, in.filePath),
			root:             candRoot,
			fromProject:      fromProject,
			executableConfig: formatterMayLoadWorkspaceCode(cand.name),
		}
	}

	return formatPlan{kind: formatPlanNone}
}

func lookupFormatCommand(commands map[string]string, langID string) (string, bool) {
	if len(commands) == 0 || langID == "" {
		return "", false
	}
	if cmd, ok := commands[langID]; ok && strings.TrimSpace(cmd) != "" {
		return cmd, true
	}
	if alias := lspConfigLanguageKey(langID); alias != langID {
		if cmd, ok := commands[alias]; ok && strings.TrimSpace(cmd) != "" {
			return cmd, true
		}
	}
	if family := lspConfigFamilyKey(langID); family != langID {
		if cmd, ok := commands[family]; ok && strings.TrimSpace(cmd) != "" {
			return cmd, true
		}
	}
	return "", false
}

func isLanguageExcludedFromFormatOnSave(excludes []string, langID string) bool {
	if len(excludes) == 0 || langID == "" {
		return false
	}
	if slices.Contains(excludes, langID) {
		return true
	}
	if alias := lspConfigLanguageKey(langID); alias != langID && slices.Contains(excludes, alias) {
		return true
	}
	return false
}

func builtinFormattersForLanguage(langID string) []builtinFormatter {
	var out []builtinFormatter
	for _, f := range builtinFormatters {
		if slices.Contains(f.languages, langID) {
			out = append(out, f)
		}
	}
	return out
}

func localPathsForFormatterProgram(prog, langID string) []string {
	base := stripExecutableExt(prog)
	for _, f := range builtinFormatters {
		if f.name == base || (len(f.command) > 0 && f.command[0] == base) {
			return f.localPaths
		}
	}
	switch lspConfigFamilyKey(langID) {
	case "typescript", "vue", "svelte", "html", "css", "json", "yaml", "markdown":
		return []string{filepath.Join("node_modules", ".bin", base)}
	case "python":
		return []string{filepath.Join(".venv", "bin", base), filepath.Join("venv", "bin", base)}
	}
	return nil
}

func formatProjectRoot(workspaceRoot, filePath, langID string) string {
	var markers []string
	for _, f := range builtinFormattersForLanguage(langID) {
		markers = append(markers, f.rootMarkers...)
	}
	if root := lspProjectRootForLanguage(workspaceRoot, filePath, langID, markers); root != "" {
		return root
	}
	if workspaceRoot != "" {
		return workspaceRoot
	}
	if filePath != "" {
		return filepath.Dir(filePath)
	}
	return ""
}

func formatWorkDir(root, filePath string) string {
	if root != "" {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root
		}
	}
	if filePath != "" {
		dir := filepath.Dir(filePath)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// findFormatterConfigFile walks upward from filePath up to workspaceRoot
// looking for any project configuration file belonging to cand.
func findFormatterConfigFile(workspaceRoot, filePath string, cand builtinFormatter) string {
	if len(cand.configMarkers) == 0 && cand.packageJSONKey == "" && cand.pyprojectMark == "" {
		return ""
	}
	start := ""
	if filePath != "" {
		start = filepath.Dir(filePath)
	} else if workspaceRoot != "" {
		start = workspaceRoot
	}
	if start == "" {
		return ""
	}
	stop := ""
	if workspaceRoot != "" {
		stop = filepath.Clean(workspaceRoot)
	}
	dir := filepath.Clean(start)
	for depth := 0; depth < 32; depth++ {
		for _, marker := range cand.configMarkers {
			p := filepath.Join(dir, marker)
			if isRegularFile(p) {
				return p
			}
		}
		if cand.packageJSONKey != "" {
			pkg := filepath.Join(dir, "package.json")
			if packageJSONHasKey(pkg, cand.packageJSONKey) {
				return pkg
			}
		}
		if cand.pyprojectMark != "" {
			pp := filepath.Join(dir, "pyproject.toml")
			if fileContainsText(pp, cand.pyprojectMark) {
				return pp
			}
		}
		if stop != "" && pathutil.Same(dir, stop) {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		if stop != "" && !pathInside(parent, stop) && !pathutil.Same(parent, stop) {
			break
		}
		dir = parent
	}
	return ""
}

var (
	errNotRegularFile = errors.New("not a regular file")
	errFileTooLarge   = errors.New("file exceeds size limit")
)

// readRegularFileLimited verifies via Stat (before Open, so FIFOs and special
// devices never block in open(2)) and via f.Stat + io.LimitReader that path is
// a regular file no larger than maxBytes, then returns its bytes.
func readRegularFileLimited(path string, maxBytes int64) ([]byte, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, errNotRegularFile
	}
	if info.Size() > maxBytes {
		return nil, info, errFileTooLarge
	}
	return readOpenedRegularFileLimited(path, maxBytes)
}

func readOpenedRegularFileLimited(path string, maxBytes int64) ([]byte, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, errNotRegularFile
	}
	if info.Size() > maxBytes {
		return nil, info, errFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, info, err
	}
	if int64(len(data)) > maxBytes {
		return nil, info, errFileTooLarge
	}
	return data, info, nil
}

func packageJSONHasKey(path, key string) bool {
	data, _, err := readRegularFileLimited(path, 512<<10)
	if err != nil || len(data) == 0 {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return false
	}
	_, ok := obj[key]
	return ok
}

func fileContainsText(path, needle string) bool {
	data, _, err := readRegularFileLimited(path, 512<<10)
	if err != nil || len(data) == 0 {
		return false
	}
	return strings.Contains(string(data), needle)
}

func expandFormatArgs(args []string, filePath, root string, tabSize int) []string {
	if len(args) == 0 {
		return nil
	}
	relFile := filePath
	if root != "" && filePath != "" {
		if r, err := filepath.Rel(root, filePath); err == nil {
			relFile = r
		}
	}
	dir := ""
	ext := ""
	if filePath != "" {
		dir = filepath.Dir(filePath)
		ext = filepath.Ext(filePath)
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	replacer := strings.NewReplacer(
		"{file}", filePath,
		"{relfile}", relFile,
		"{dir}", dir,
		"{root}", root,
		"{ext}", ext,
		"{tabSize}", strconv.Itoa(tabSize),
	)
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = replacer.Replace(arg)
	}
	return out
}

func findFormatterExecutable(name, projectRoot, workspaceRoot string, localPaths, env []string, preferLocal bool) (string, bool, bool) {
	if preferLocal && name != "" && !filepath.IsAbs(name) && !strings.ContainsRune(name, filepath.Separator) && !strings.ContainsRune(name, '/') {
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
	}
	return findExecutableWithOrigin(name, projectRoot, workspaceRoot, localPaths, env)
}
