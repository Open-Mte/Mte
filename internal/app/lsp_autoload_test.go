package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func writeExecutableStub(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestLSPLanguageIDsForExtendedRegistryAndMonorepoRoots(t *testing.T) {
	reg := languages.Default()
	cases := []struct {
		file string
		want string
	}{
		{"App.tsx", "typescriptreact"},
		{"index.ts", "typescript"},
		{"App.jsx", "javascriptreact"},
		{"App.vue", "vue"},
		{"App.svelte", "svelte"},
		{"style.scss", "scss"},
	}
	for _, tc := range cases {
		lang := reg.For(tc.file)
		if lang == nil {
			t.Fatalf("registry.For(%q) returned nil", tc.file)
		}
		if got := lspLanguageID(lang, tc.file); got != tc.want {
			t.Fatalf("lspLanguageID(%s, %q) = %q, want %q", lang.Name, tc.file, got, tc.want)
		}
	}

	// Frontend monorepo: outermost package.json within workspace is chosen.
	ws := t.TempDir()
	pkgDir := filepath.Join(ws, "packages", "web", "src")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, ws, "package.json", `{"name":"monorepo"}`)
	write(t, filepath.Join(ws, "packages", "web"), "package.json", `{"name":"web"}`)
	if got := lspProjectRootForLanguage(ws, filepath.Join(pkgDir, "App.tsx"), "typescriptreact", rootMarkersForLanguage("typescriptreact")); got != ws {
		t.Fatalf("frontend monorepo root = %q, want %q", got, ws)
	}

	// Rust Cargo workspace with exclude: excluded crate gets its own root, included crate gets workspace root.
	rustWS := t.TempDir()
	write(t, rustWS, "Cargo.toml", "[workspace]\nmembers = [\"crates/*\"]\nexclude = [\"examples/isolated\"]\n")
	write(t, filepath.Join(rustWS, "crates", "core"), "Cargo.toml", "[package]\nname = \"core\"\n")
	write(t, filepath.Join(rustWS, "examples", "isolated"), "Cargo.toml", "[package]\nname = \"iso\"\n")
	if got := lspProjectRootForLanguage(rustWS, filepath.Join(rustWS, "crates", "core", "src", "lib.rs"), "rust", rootMarkersForLanguage("rust")); got != rustWS {
		t.Fatalf("included rust crate root = %q, want %q", got, rustWS)
	}
	wantIso := filepath.Join(rustWS, "examples", "isolated")
	if got := lspProjectRootForLanguage(rustWS, filepath.Join(wantIso, "src", "main.rs"), "rust", rootMarkersForLanguage("rust")); got != wantIso {
		t.Fatalf("excluded rust crate root = %q, want %q", got, wantIso)
	}

	// Go workspace prefers go.work over outer go.mod.
	goWS := t.TempDir()
	write(t, goWS, "go.mod", "module root\n")
	subGo := filepath.Join(goWS, "sub")
	write(t, subGo, "go.work", "go 1.24\n")
	write(t, filepath.Join(subGo, "svc"), "go.mod", "module svc\n")
	if got := lspProjectRootForLanguage(goWS, filepath.Join(subGo, "svc", "main.go"), "go", rootMarkersForLanguage("go")); got != subGo {
		t.Fatalf("go.work root = %q, want %q", got, subGo)
	}
}

func TestLSPTypeScript5And7AndVueDetection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	t.Run("prefers typescript-language-server when project has tsserver.js", func(t *testing.T) {
		ws := t.TempDir()
		binDir := t.TempDir()
		write(t, ws, "package.json", `{"devDependencies":{"typescript":"^5.8.0"}}`)
		write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
		tsls := filepath.Join(binDir, tsServerProgram)
		writeExecutableStub(t, tsls, "#!/bin/sh\n")

		res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "App.tsx"), "typescriptreact", nil, nil, []string{"PATH=" + binDir}, nil)
		if res.server == nil || res.server.name != tsServerProgram || res.server.fromProject {
			t.Fatalf("unexpected resolution: %+v", res)
		}
	})

	t.Run("skips unusable typescript-language-server on TS7 and falls back to native tsc", func(t *testing.T) {
		ws := t.TempDir()
		binDir := t.TempDir()
		write(t, ws, "package.json", `{"devDependencies":{"typescript":"^7.0.0"}}`)
		// TS 7 package has package.json + lib/ without tsserver.js.
		write(t, ws, "node_modules/typescript/package.json", `{"name":"typescript","version":"7.0.0"}`)
		if err := os.MkdirAll(filepath.Join(ws, "node_modules", "typescript", "lib"), 0o755); err != nil {
			t.Fatal(err)
		}
		nativeTSC := filepath.Join(ws, "node_modules", ".bin", tsNativeProgram)
		writeExecutableStub(t, nativeTSC, "#!/bin/sh\n")

		// Install typescript-language-server with a package.json next to binDir but NO tsserver.js.
		write(t, binDir, "node_modules/typescript-language-server/package.json", `{"name":"typescript-language-server"}`)
		writeExecutableStub(t, filepath.Join(binDir, tsServerProgram), "#!/bin/sh\n")

		res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "index.ts"), "typescript", nil, nil, []string{"PATH=" + binDir}, nil)
		if res.server == nil {
			t.Fatalf("expected TS 7 native fallback, got %+v", res)
		}
		if res.server.name != tsNativeProgram || !res.server.fromProject {
			t.Fatalf("got server %+v, want project-local TS7 tsc", res.server)
		}
		if got := strings.Join(res.server.command[1:], " "); got != "--lsp --stdio" {
			t.Fatalf("TS7 args = %q, want --lsp --stdio", got)
		}
	})

	t.Run("does not treat TS5/6 tsc as native LSP", func(t *testing.T) {
		ws := t.TempDir()
		write(t, ws, "package.json", `{"devDependencies":{"typescript":"^5.8.0"}}`)
		write(t, ws, "node_modules/typescript/package.json", `{"name":"typescript","version":"5.8.0"}`)
		write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
		writeExecutableStub(t, filepath.Join(ws, "node_modules", ".bin", tsNativeProgram), "#!/bin/sh\n")

		res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "index.ts"), "typescript", nil, nil, []string{"PATH="}, nil)
		if res.server != nil {
			t.Fatalf("TS 5/6 tsc must not be selected as LSP: %+v", res.server)
		}
	})

	t.Run("auto-detects vtsls when typescript-language-server is absent", func(t *testing.T) {
		ws := t.TempDir()
		binDir := t.TempDir()
		write(t, ws, "package.json", `{}`)
		writeExecutableStub(t, filepath.Join(binDir, "vtsls"), "#!/bin/sh\n")

		res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "App.tsx"), "typescriptreact", nil, nil, []string{"PATH=" + binDir}, nil)
		if res.server == nil || res.server.name != "vtsls" {
			t.Fatalf("expected vtsls, got %+v", res)
		}
	})

	t.Run("attaches @vue/typescript-plugin in Vue projects", func(t *testing.T) {
		ws := t.TempDir()
		binDir := t.TempDir()
		write(t, ws, "package.json", `{"dependencies":{"vue":"^3.5.0"}}`)
		write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
		writeExecutableStub(t, filepath.Join(binDir, tsServerProgram), "#!/bin/sh\n")
		writeExecutableStub(t, filepath.Join(binDir, vueServerProgram), "#!/bin/sh\n")
		write(t, binDir, "node_modules/@vue/language-server/package.json", `{"name":"@vue/language-server"}`)

		res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "main.ts"), "typescript", nil, nil, []string{"PATH=" + binDir}, nil)
		if res.server == nil || len(res.server.initOptions) == 0 {
			t.Fatalf("expected vue plugin initOptions, got %+v", res.server)
		}
		if !strings.Contains(res.server.key.initOptions, vueTSPluginName) {
			t.Fatalf("initOptions = %q, want %q", res.server.key.initOptions, vueTSPluginName)
		}
	})
}

func TestLSPInstallPlanResolution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	binDir := t.TempDir()
	writeExecutableStub(t, filepath.Join(binDir, "npm"), "#!/bin/sh\n")
	writeExecutableStub(t, filepath.Join(binDir, "go"), "#!/bin/sh\n")
	writeExecutableStub(t, filepath.Join(binDir, "uv"), "#!/bin/sh\n")
	writeExecutableStub(t, filepath.Join(binDir, "rustup"), "#!/bin/sh\n")
	env := []string{"PATH=" + binDir}

	// TS project with local tsserver.js -> only installs typescript-language-server.
	ts5Proj := t.TempDir()
	write(t, ts5Proj, "node_modules/typescript/lib/tsserver.js", "// ts5")
	plan := resolveLSPInstallPlanForOS(ts5Proj, "typescriptreact", "", env, "darwin")
	if plan == nil || !plan.available() || plan.commandLine() != "npm install -g typescript-language-server" {
		t.Fatalf("TS5 install plan = %+v", plan)
	}

	// Standalone/bare project without typescript -> installs typescript alongside server.
	bareProj := t.TempDir()
	plan = resolveLSPInstallPlanForOS(bareProj, "typescript", "", env, "darwin")
	if plan == nil || !plan.available() || plan.commandLine() != "npm install -g typescript-language-server typescript" {
		t.Fatalf("bare TS install plan = %+v", plan)
	}

	// TS7 project (no tsserver.js) -> NeedsTypeScript for typescript-language-server, or falls through to vtsls if available.
	ts7Proj := t.TempDir()
	write(t, ts7Proj, "node_modules/typescript/package.json", `{"name":"typescript","version":"7.0.0"}`)
	if err := os.MkdirAll(filepath.Join(ts7Proj, "node_modules", "typescript", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan = resolveLSPInstallPlanForOS(ts7Proj, "typescript", tsServerProgram, env, "darwin")
	if plan == nil || plan.status != lspInstallNeedsTypeScript {
		t.Fatalf("TS7 explicit ts-ls install plan = %+v, want NeedsTypeScript", plan)
	}

	// Missing package manager -> MissingTool with instructions.
	plan = resolveLSPInstallPlanForOS(ts5Proj, "typescript", "", []string{"PATH="}, "darwin")
	if plan == nil || plan.available() || plan.status != lspInstallMissingTool || !strings.Contains(plan.instructions(), "npm") {
		t.Fatalf("missing npm plan = %+v", plan)
	}

	// Other languages: Go, Python, Rust, Vue.
	if p := resolveLSPInstallPlanForOS(bareProj, "go", "", env, "darwin"); p == nil || !p.available() || p.serverName != "gopls" {
		t.Fatalf("go install plan = %+v", p)
	}
	if p := resolveLSPInstallPlanForOS(bareProj, "python", "", env, "darwin"); p == nil || !p.available() || p.serverName != "basedpyright-langserver" {
		t.Fatalf("python install plan = %+v", p)
	}
	if p := resolveLSPInstallPlanForOS(bareProj, "rust", "", env, "darwin"); p == nil || !p.available() || p.serverName != "rust-analyzer" {
		t.Fatalf("rust install plan = %+v", p)
	}
	if p := resolveLSPInstallPlanForOS(bareProj, "vue", "", env, "darwin"); p == nil || !p.available() || p.serverName != vueServerProgram {
		t.Fatalf("vue install plan = %+v", p)
	}
}

func TestLSPProjectSecurityBoundaryPersistenceAndAutoStartToggle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	tsFile := filepath.Join(ws, "App.tsx")
	write(t, ws, "package.json", `{"devDependencies":{"typescript":"^5.8.0"}}`)
	write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
	write(t, ws, "App.tsx", "export const App = () => <div/>;\n")

	// Project-local binary in node_modules/.bin that runs our LSP test helper.
	localBin := filepath.Join(ws, "node_modules", ".bin", tsServerProgram)
	writeExecutableStub(t, localBin, "#!/bin/sh\nexec \""+os.Args[0]+"\" -test.run=TestAppLSPHelperProcess\n")

	runApp := func() (*app, *document, chan func(), *[]ui.Toast) {
		a := newConfiguredApp(ws, store)
		events := make(chan func(), 64)
		a.lsp.postFunc = func(fn func()) { events <- fn }
		toasts := &[]ui.Toast{}
		a.lsp.toastFunc = func(toast ui.Toast) { *toasts = append(*toasts, toast) }
		a.lsp.envFunc = func() []string {
			return []string{"PATH=", "MTE_APP_LSP_HELPER=1", "MTE_APP_LSP_DEF_URI="}
		}
		a.lsp.idleTimeout = time.Hour
		text, f, err := textfile.OpenPreferred(tsFile, "", "")
		if err != nil {
			t.Fatal(err)
		}
		d := a.textDocument(tsFile, text, f)
		a.initTextDocument(d, nil)
		a.addTab(d, 0, 0, false, nil)
		a.lsp.reconcile(a)
		return a, d, events, toasts
	}

	pump := func(events chan func(), cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-events:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for LSP state")
			}
		}
	}

	// First open: even with lsp.autoStart=true, project-local binary must wait for approval.
	a1, d1, ev1, toasts1 := runApp()
	defer a1.lsp.reset(a1)
	pump(ev1, func() bool {
		st := a1.lsp.statusFor(a1, d1)
		return st.needsApproval && st.pendingSpec != nil && st.pendingSpec.fromProject && len(*toasts1) == 1
	})
	if (*toasts1)[0].OnAction == nil {
		t.Fatal("expected approval toast action")
	}
	(*toasts1)[0].OnAction()
	pump(ev1, func() bool {
		_, srv, _ := a1.lsp.readyBinding(d1)
		return srv != nil
	})
	a1.lsp.waitPolicy()
	a1.lsp.reset(a1)

	// Second open in fresh app instance: persisted approval auto-starts immediately.
	a2, d2, ev2, toasts2 := runApp()
	defer a2.lsp.reset(a2)
	pump(ev2, func() bool {
		_, srv, _ := a2.lsp.readyBinding(d2)
		return srv != nil
	})
	if len(*toasts2) != 0 {
		t.Fatalf("unexpected approval toast after prior trust: %+v", *toasts2)
	}

	// Disabling project stops the server and revokes approval.
	a2.lsp.disableProject(a2, ws)
	a2.lsp.waitPolicy()
	if st := a2.lsp.statusFor(a2, d2); !st.projectDisabled || st.server != nil {
		t.Fatalf("expected projectDisabled without running server, got %+v", st)
	}

	// Third open: disabled project remains disabled and does not auto-start or toast.
	a3, d3, ev3, toasts3 := runApp()
	defer a3.lsp.reset(a3)
	pump(ev3, func() bool {
		return a3.lsp.statusFor(a3, d3).projectDisabled
	})
	if len(*toasts3) != 0 {
		t.Fatalf("disabled project should not show toast: %+v", *toasts3)
	}
}

func TestLSPCandidateFallbackAndInstallRecovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	pyFile := filepath.Join(ws, "app.py")
	write(t, ws, "pyproject.toml", "[project]\nname = \"demo\"\n")
	write(t, ws, "app.py", "def hello():\n    return 1\n")

	// Primary Python candidate exits immediately (broken); secondary candidate runs helper LSP.
	writeExecutableStub(t, filepath.Join(binDir, "basedpyright-langserver"), "#!/bin/sh\nexit 1\n")
	writeExecutableStub(t, filepath.Join(binDir, "pyright-langserver"), "#!/bin/sh\nexec \""+os.Args[0]+"\" -test.run=TestAppLSPHelperProcess\n")

	a := newApp(ws)
	a.trustWorkspace(ws)
	events := make(chan func(), 64)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.envFunc = func() []string {
		return []string{"PATH=" + binDir, "MTE_APP_LSP_HELPER=1", "MTE_APP_LSP_DEF_URI="}
	}
	a.lsp.idleTimeout = time.Hour
	defer a.lsp.reset(a)

	text, f, err := textfile.OpenPreferred(pyFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(pyFile, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)
	a.lsp.reconcile(a)

	deadline := time.After(5 * time.Second)
	for {
		_, srv, _ := a.lsp.readyBinding(d)
		if srv != nil && srv.spec.name == "pyright-langserver" {
			break
		}
		select {
		case fn := <-events:
			fn()
		case <-deadline:
			t.Fatalf("expected fallback to pyright-langserver, status=%+v", a.lsp.statusFor(a, d))
		}
	}

	// Now test missing-LSP install recovery on a Go file.
	goBinDir := t.TempDir()
	writeExecutableStub(t, filepath.Join(goBinDir, "go"), "#!/bin/sh\n")
	goWS := t.TempDir()
	goFile := filepath.Join(goWS, "main.go")
	write(t, goWS, "go.mod", "module demo\n")
	write(t, goWS, "main.go", "package main\nfunc main() {}\n")

	a2 := newApp(goWS)
	a2.trustWorkspace(goWS)
	events2 := make(chan func(), 64)
	a2.lsp.postFunc = func(fn func()) { events2 <- fn }
	var toasts []ui.Toast
	a2.lsp.toastFunc = func(toast ui.Toast) { toasts = append(toasts, toast) }
	a2.lsp.envFunc = func() []string {
		return []string{"PATH=" + goBinDir, "MTE_APP_LSP_HELPER=1", "MTE_APP_LSP_DEF_URI="}
	}
	a2.lsp.idleTimeout = time.Hour
	defer a2.lsp.reset(a2)

	// Mock terminal command runner: "install" gopls into goBinDir and report exit code 0.
	a2.terminals.runCommand = func(dir, title string, command, env []string, onExit func(int)) (terminalSession, error) {
		writeExecutableStub(t, filepath.Join(goBinDir, "gopls"), "#!/bin/sh\nexec \""+os.Args[0]+"\" -test.run=TestAppLSPHelperProcess\n")
		onExit(0)
		return &fakeTerminalSession{title: title, dir: dir}, nil
	}

	gText, gf, err := textfile.OpenPreferred(goFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	gd := a2.textDocument(goFile, gText, gf)
	a2.initTextDocument(gd, nil)
	a2.addTab(gd, 0, 0, false, nil)
	a2.lsp.reconcile(a2)

	pump2 := func(cond func() bool) {
		t.Helper()
		dl := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-events2:
				fn()
			case <-dl:
				t.Fatalf("timed out waiting for install recovery, status=%+v toasts=%+v", a2.lsp.statusFor(a2, gd), toasts)
			}
		}
	}

	pump2(func() bool {
		st := a2.lsp.statusFor(a2, gd)
		return st.install != nil && st.install.available() && len(toasts) == 1
	})
	toasts[0].OnAction()

	pump2(func() bool {
		_, srv, _ := a2.lsp.readyBinding(gd)
		return srv != nil && srv.spec.name == "gopls"
	})
}

type fakeTerminalSession struct {
	title string
	dir   string
}

func (f *fakeTerminalSession) View() ui.Element { return ui.Box() }
func (f *fakeTerminalSession) Close()           {}
func (f *fakeTerminalSession) Title() string    { return f.title }
func (f *fakeTerminalSession) Dir() string      { return f.dir }
func (f *fakeTerminalSession) Clear()           {}
func (f *fakeTerminalSession) Find()            {}
