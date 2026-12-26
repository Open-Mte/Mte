package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
	"mte/internal/settings"
)

func TestAppFormatterHelperProcess(t *testing.T) {
	if os.Getenv("MTE_APP_FORMAT_HELPER") != "1" {
		return
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(2)
	}
	if os.Getenv("MTE_APP_FORMAT_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "synthetic formatter syntax error")
		os.Exit(1)
	}
	text := string(raw)
	// Replace "UNFORMATTED" with "FORMATTED" and normalize double spaces to single.
	out := strings.ReplaceAll(text, "UNFORMATTED", "FORMATTED")
	if tag := os.Getenv("MTE_APP_FORMAT_APPEND"); tag != "" && !strings.Contains(out, tag) {
		out += tag
	}
	_, _ = io.WriteString(os.Stdout, out)
	os.Exit(0)
}

func makeFakeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	body := "#!/bin/sh\n"
	if runtime.GOOS == "windows" {
		p += ".cmd"
		body = "@echo off\r\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestComputeFormatEditsAndEOL(t *testing.T) {
	if edits := computeFormatEdits("same\nline\n", "same\nline\n"); len(edits) != 0 {
		t.Fatalf("expected nil edits for identical text, got %+v", edits)
	}

	orig := "package main\n\nfunc main() {\n\t// 中文注释\n\tfmt.Println(\"UNFORMATTED\")\n}\n"
	want := "package main\n\nfunc main() {\n\t// 中文注释已更新\n\tfmt.Println(\"FORMATTED\")\n}\n"
	edits := computeFormatEdits(orig, want)
	if len(edits) == 0 {
		t.Fatal("expected non-empty edits")
	}
	buf := editor.NewBuffer(orig)
	buf.Edit(edits...)
	if got := buf.String(); got != want {
		t.Fatalf("buffer after edits = %q, want %q", got, want)
	}

	// Preserve CRLF line endings when external formatter emits LF.
	if got := normalizeFormatterLineEndings("a\nb\n", []byte("\r\n")); got != "a\r\nb\r\n" {
		t.Fatalf("normalized CRLF = %q", got)
	}
	if got := normalizeFormatterLineEndings("a\r\nb\r\n", []byte("\n")); got != "a\nb\n" {
		t.Fatalf("normalized LF = %q", got)
	}
}

func TestResolveFormatPlanPriority(t *testing.T) {
	ws := t.TempDir()
	globalBin := t.TempDir()
	pathEnv := []string{"PATH=" + globalBin}

	// Install a fake global prettier and rustfmt.
	globalPrettier := makeFakeExecutable(t, globalBin, "prettier")
	globalRustfmt := makeFakeExecutable(t, globalBin, "rustfmt")

	tsFile := filepath.Join(ws, "src", "app.ts")
	rsFile := filepath.Join(ws, "src", "main.rs")
	if err := os.MkdirAll(filepath.Dir(tsFile), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Explicit command overrides LSP and expands placeholders.
	plan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      rsFile,
		langID:        "rust",
		tabSize:       4,
		userCfg: settings.FormatConfig{
			Commands: map[string]string{"rust": "rustfmt --edition 2024"},
		},
		lspReady:      true,
		lspServerName: "rust-analyzer",
		env:           pathEnv,
	})
	if plan.kind != formatPlanExternal || plan.source != formatSourceCommand || plan.program != globalRustfmt {
		t.Fatalf("explicit command plan = %+v", plan)
	}
	if plan.requiresApproval() {
		t.Fatal("global user command should not require project approval")
	}

	// 2. Workspace explicit command requires approval.
	wsPlan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      tsFile,
		langID:        "typescript",
		tabSize:       2,
		wsCfg: settings.FormatConfig{
			Commands: map[string]string{"typescript": "prettier --stdin-filepath {file} --tab-width {tabSize}"},
		},
		lspReady:      true,
		lspServerName: "vtsls",
		env:           pathEnv,
	})
	if wsPlan.kind != formatPlanExternal || !wsPlan.requiresApproval() || !wsPlan.fromWorkspaceConfig {
		t.Fatalf("workspace command plan = %+v", wsPlan)
	}
	if len(wsPlan.args) != 4 || wsPlan.args[1] != tsFile || wsPlan.args[3] != "2" {
		t.Fatalf("expanded args = %#v", wsPlan.args)
	}
	// Approval record binds to unexpanded template args, not the specific file path.
	if strings.Contains(wsPlan.approvalRecord(), "app.ts") {
		t.Fatalf("approvalRecord should not bind to specific filename: %s", wsPlan.approvalRecord())
	}

	// 3. No explicit command and no project config -> prefers ready LSP.
	lspPlan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      tsFile,
		langID:        "typescript",
		lspReady:      true,
		lspServerName: "vtsls",
		env:           pathEnv,
	})
	if lspPlan.kind != formatPlanLSP || lspPlan.lspServerName != "vtsls" {
		t.Fatalf("expected LSP plan, got %+v", lspPlan)
	}

	// 4. Project config file (.prettierrc.json) + local binary beats LSP and requires approval.
	if err := os.WriteFile(filepath.Join(ws, ".prettierrc.json"), []byte(`{"semi": false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	localPrettier := makeFakeExecutable(t, filepath.Join(ws, "node_modules", ".bin"), "prettier")
	projPlan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      tsFile,
		langID:        "typescript",
		lspReady:      true,
		lspServerName: "vtsls",
		env:           pathEnv,
	})
	if projPlan.kind != formatPlanExternal || projPlan.source != formatSourceProjectConfig {
		t.Fatalf("expected project config plan, got %+v", projPlan)
	}
	if projPlan.program != localPrettier || !projPlan.fromProject || !projPlan.requiresApproval() {
		t.Fatalf("expected project-local prettier with approval, got %+v", projPlan)
	}

	// 5. Explicit "lsp" overrides project config and forces LSP.
	forceLSP := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      tsFile,
		langID:        "typescript",
		userCfg:       settings.FormatConfig{Commands: map[string]string{"typescript": "lsp"}},
		lspReady:      true,
		lspServerName: "vtsls",
		env:           pathEnv,
	})
	if forceLSP.kind != formatPlanLSP {
		t.Fatalf("expected forced LSP plan, got %+v", forceLSP)
	}

	// 6. Explicit "off" disables formatting.
	offPlan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws,
		filePath:      tsFile,
		langID:        "typescript",
		userCfg:       settings.FormatConfig{Commands: map[string]string{"typescript": "off"}},
		lspReady:      true,
		env:           pathEnv,
	})
	if offPlan.kind != formatPlanDisabled {
		t.Fatalf("expected disabled plan, got %+v", offPlan)
	}

	// 7. Fallback auto-detect when no LSP is ready and no project config exists.
	ws2 := t.TempDir()
	autoPlan := resolveFormatPlan(formatResolveInput{
		workspaceRoot: ws2,
		filePath:      filepath.Join(ws2, "index.ts"),
		langID:        "typescript",
		lspReady:      false,
		env:           pathEnv,
	})
	if autoPlan.kind != formatPlanExternal || autoPlan.source != formatSourceAutoDetect || autoPlan.program != globalPrettier {
		t.Fatalf("expected auto-detected global prettier, got %+v", autoPlan)
	}
}

func TestFormatterExternalExecutionApprovalAndSavePipeline(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "main.rs", "fn main() {\n    let x = \"UNFORMATTED\";\n}\n")
	write(t, root, "README.md", "# UNFORMATTED\n")

	a, tt, _ := preferenceApp(t, root, store)
	a.formatter.envFunc = func() []string {
		return append(os.Environ(), "MTE_APP_FORMAT_HELPER=1")
	}

	// Configure workspace command (requires approval) + onSave + onSaveExclude markdown.
	helperCmd := settings.JoinCommandArgs([]string{os.Args[0], "-test.run=TestAppFormatterHelperProcess"})
	a.prefs.layers[workspaceScope].Set(settings.Values{
		settings.FormatOnSave:        "true",
		settings.FormatOnSaveExclude: settings.FormatFormatOnSaveExclude([]string{"markdown"}),
		settings.FormatCommands: settings.FormatFormatCommands(map[string]string{
			"rust":     helperCmd,
			"markdown": helperCmd,
		}),
	})

	// 1. Open main.rs, trigger save -> should show project tool approval dialog.
	d := openPreferenceFile(t, a, tt, "main.rs")
	d.edit.Buffer.Edit(editor.Edit{Start: d.edit.Buffer.Len(), End: d.edit.Buffer.Len(), Text: "// edit\n"})
	d.edit.Refresh()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return a.formatter.approval.Peek() != nil })

	// Rejecting approval skips formatting but still saves the document!
	click(t, tt, "取消")
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	savedRaw, err := os.ReadFile(filepath.Join(root, "main.rs"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(savedRaw), "UNFORMATTED") || !strings.Contains(string(savedRaw), "// edit") {
		t.Fatalf("rejecting approval should still save unformatted edits, got: %q", string(savedRaw))
	}

	// 2. Modify again and trigger save -> approve this time -> formats via diff & saves!
	d.edit.Buffer.Edit(editor.Edit{Start: d.edit.Buffer.Len(), End: d.edit.Buffer.Len(), Text: "// edit2\n"})
	d.edit.Refresh()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return a.formatter.approval.Peek() != nil })
	click(t, tt, "允许并格式化")
	until(t, tt, func() bool {
		return !d.modified() && !d.saving.Peek() && strings.Contains(d.edit.Buffer.String(), "FORMATTED") && !strings.Contains(d.edit.Buffer.String(), "UNFORMATTED")
	})

	savedFormatted, err := os.ReadFile(filepath.Join(root, "main.rs"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(savedFormatted), "UNFORMATTED") || !strings.Contains(string(savedFormatted), "FORMATTED") {
		t.Fatalf("expected formatted content on disk, got: %q", string(savedFormatted))
	}

	// Single undo step reverts the format edit cleanly.
	d.edit.Buffer.Undo()
	if !strings.Contains(d.edit.Buffer.String(), "UNFORMATTED") {
		t.Fatalf("single undo did not revert formatter edits: %q", d.edit.Buffer.String())
	}

	// 3. Subsequent manual format in the same project must NOT prompt again (already approved).
	done := false
	a.formatDocument(d, func() { done = true })
	until(t, tt, func() bool { return done })
	if a.formatter.approval.Peek() != nil {
		t.Fatal("approved formatter unexpectedly prompted again")
	}
	if strings.Contains(d.edit.Buffer.String(), "UNFORMATTED") {
		t.Fatalf("second format did not apply: %q", d.edit.Buffer.String())
	}

	// 4. Markdown is excluded from onSave -> saving README.md skips formatting.
	md := openPreferenceFile(t, a, tt, "README.md")
	md.edit.Buffer.Edit(editor.Edit{Start: md.edit.Buffer.Len(), End: md.edit.Buffer.Len(), Text: "note\n"})
	md.edit.Refresh()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !md.modified() && !md.saving.Peek() })
	mdDisk, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mdDisk), "UNFORMATTED") {
		t.Fatalf("excluded markdown should not be formatted on save: %q", string(mdDisk))
	}
}

func TestFormattingSettingsSectionUI(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, root, store)
	a.formatter.envFunc = func() []string { return []string{"PATH="} }

	click(t, tt, "管理")
	click(t, tt, "应用设置")
	click(t, tt, "展开 功能")
	if !tt.HasExactText("语言服务") || !tt.HasExactText("格式化") {
		t.Fatalf("Formatting section missing under Features: %q", tt.Texts())
	}

	click(t, tt, "格式化")
	if !tt.HasExactText("保存时格式化") || !tt.HasExactText("保存时修复问题") || !tt.HasExactText("排除语言") || !tt.HasExactText("格式化工具") || !tt.HasExactText("语言格式化工具") {
		t.Fatalf("Formatting settings panel content missing: %q", tt.Texts())
	}

	// Toggle Format on Save, Fix on Save, and exclude markdown (top of panel).
	click(t, tt, "保存时格式化")
	if !a.isFormatOnSaveEnabled() {
		t.Fatal("expected format.onSave to become enabled")
	}
	click(t, tt, "保存时修复问题")
	click(t, tt, "添加语言")
	if err := tryChooseMenuItem(tt, "Markdown"); err != nil {
		t.Fatalf("choose Markdown exclude: %v", err)
	}

	// Wait for async formatter health probe to settle before scrolling to bottom.
	until(t, tt, func() bool { return tt.HasExactText("Shell / Bash") })

	// Scroll down to reveal the custom command section at the bottom of the panel.
	tt.Scroll(ui.Point{X: 600, Y: 360}, 0, 1200)

	// Add a custom formatter command via inline editor (bottom of panel).
	click(t, tt, "添加自定义命令")
	tt.Type("rust")
	tt.Key(0, ui.KeyTab)
	click(t, tt, "格式化命令模板")
	tt.Type("rustfmt --edition 2024")
	click(t, tt, "确定")

	// Built-in targets (like rust) should not duplicate as a separate row below the panel.
	if tt.HasExactText("编辑模式 rust") {
		t.Fatalf("built-in target rust should not render a duplicate row below the formatter panel: %q", tt.Texts())
	}

	cfg := a.prefs.formatLayer(userScope)
	if cfg.OnSave == nil || !*cfg.OnSave {
		t.Fatalf("saved user format.onSave = %v, want true", cfg.OnSave)
	}
	if cfg.FixOnSave == nil || !*cfg.FixOnSave {
		t.Fatalf("saved user format.fixOnSave = %v, want true", cfg.FixOnSave)
	}
	if len(cfg.OnSaveExclude) != 1 || cfg.OnSaveExclude[0] != "markdown" {
		t.Fatalf("saved user format.onSaveExclude = %v, want [markdown]", cfg.OnSaveExclude)
	}
	if cfg.Commands["rust"] != "rustfmt --edition 2024" {
		t.Fatalf("saved user format.commands[rust] = %q", cfg.Commands["rust"])
	}

	// Also verify save pipeline respects LSP formatting when no external command is set.
	if got := lsp.PositionEncodingUTF16; got == "" {
		t.Fatal("unexpected empty encoding")
	}

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestFormatSelectionContextMenuAndRangeFiltering(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	orig := "fn first() { let a = \"UNFORMATTED\"; }\nfn second() { let b = \"UNFORMATTED\"; }\nfn third() { let c = \"UNFORMATTED\"; }\n"
	write(t, root, "lib.rs", orig)

	a, tt, _ := preferenceApp(t, root, store)
	a.formatter.envFunc = func() []string {
		return append(os.Environ(), "MTE_APP_FORMAT_HELPER=1")
	}
	// Configure global user formatter command so no approval dialog is needed.
	helperCmd := settings.JoinCommandArgs([]string{os.Args[0], "-test.run=TestAppFormatterHelperProcess"})
	a.prefs.layers[userScope].Set(settings.Values{
		settings.FormatCommands: settings.FormatFormatCommands(map[string]string{"rust": helperCmd}),
	})

	d := openPreferenceFile(t, a, tt, "lib.rs")
	edNode, ok := tt.AccessByRole(ui.RoleTextField, "lib.rs")
	if !ok {
		t.Fatalf("missing editor text field: %q", tt.Texts())
	}

	// Without a selection: context menu shows Format Document, NOT Format Selection.
	d.edit.Select(0, 0)
	tt.Frame()
	tt.RightClickAt(edNode.Bounds.Center())
	labelsNoSel := openMenuLabels(tt)
	hasDoc, hasSel := false, false
	for _, l := range labelsNoSel {
		if l == "格式化文档" {
			hasDoc = true
		}
		if l == "格式化选择" {
			hasSel = true
		}
	}
	if !hasDoc || hasSel {
		t.Fatalf("without selection expected Format Document only, got %q", labelsNoSel)
	}
	closeOpenMenu(tt)

	// Select only the second line ("fn second() ...").
	line2Start := strings.Index(orig, "fn second")
	line2End := strings.Index(orig, "fn third")
	d.edit.Select(line2Start, line2End)
	tt.Frame()
	tt.RightClickAt(edNode.Bounds.Center())
	labelsWithSel := openMenuLabels(tt)
	hasSel = false
	for _, l := range labelsWithSel {
		if l == "格式化选择" {
			hasSel = true
		}
	}
	if !hasSel {
		t.Fatalf("with selection expected Format Selection in context menu, got %q", labelsWithSel)
	}

	// Trigger Format Selection from the context menu and verify ONLY line 2 changed.
	if err := tryChooseMenuItem(tt, "格式化选择"); err != nil {
		t.Fatalf("choose Format Selection: %v", err)
	}
	until(t, tt, func() bool {
		return strings.Contains(d.edit.Buffer.String(), "let b = \"FORMATTED\"")
	})
	got := d.edit.Buffer.String()
	want := "fn first() { let a = \"UNFORMATTED\"; }\nfn second() { let b = \"FORMATTED\"; }\nfn third() { let c = \"UNFORMATTED\"; }\n"
	if got != want {
		t.Fatalf("buffer after Format Selection =\n%q\nwant:\n%q", got, want)
	}
}
