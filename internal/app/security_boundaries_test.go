package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestSecurityVuePluginPropagatesFromProjectFlag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	globalBin := t.TempDir()
	write(t, ws, "package.json", `{"dependencies":{"vue":"^3.5.0"}}`)
	write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
	write(t, ws, "node_modules/@vue/language-server/package.json", `{"name":"@vue/language-server"}`)
	// typescript-language-server is global, while vue-language-server lives inside the project.
	writeExecutableStub(t, filepath.Join(globalBin, tsServerProgram), "#!/bin/sh\n")
	writeExecutableStub(t, filepath.Join(ws, "node_modules", ".bin", vueServerProgram), "#!/bin/sh\n")

	res := resolveLSPServerDetailed(ws, filepath.Join(ws, "src", "main.ts"), "typescript", nil, nil, []string{"PATH=" + globalBin}, nil)
	if res.server == nil {
		t.Fatalf("expected typescript-language-server resolution, got %+v", res)
	}
	if !res.server.fromProject {
		t.Fatalf("server with project-local @vue/typescript-plugin must set fromProject=true: %+v", res.server)
	}

	// Even in a trusted workspace, a server injecting a project-local plugin
	// must not silently auto-start without explicit command-bound approval.
	a := newApp(ws)
	a.trustWorkspace(ws)
	if a.lsp.mayAutoStart(a, res.server) {
		t.Fatal("mayAutoStart must reject unapproved project-local Vue plugin injection")
	}
}

func TestSecurityGlobalLSPGatedByWorkspaceTrustAndRevocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	goFile := filepath.Join(ws, "main.go")
	write(t, ws, "go.mod", "module demo\n")
	write(t, ws, "main.go", "package main\nfunc main() {}\n")
	writeExecutableStub(t, filepath.Join(binDir, "gopls"),
		"#!/bin/sh\nexec \""+os.Args[0]+"\" -test.run=TestAppLSPHelperProcess\n")

	a := newConfiguredApp(ws, store)
	events := make(chan func(), 64)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	var toasts []ui.Toast
	a.lsp.toastFunc = func(toast ui.Toast) { toasts = append(toasts, toast) }
	a.lsp.envFunc = func() []string {
		return []string{"PATH=" + binDir, "MTE_APP_LSP_HELPER=1", "MTE_APP_LSP_DEF_URI="}
	}
	a.lsp.idleTimeout = time.Hour
	defer a.lsp.reset(a)

	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-events:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for LSP trust state: %+v", a.lsp.servers)
			}
		}
	}

	text, f, err := textfile.OpenPreferred(goFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(goFile, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)
	a.lsp.reconcile(a)

	// 1. Untrusted workspace blocks even a global PATH LSP binary from auto-starting.
	pump(func() bool {
		st := a.lsp.statusFor(a, d)
		return st.needsApproval && st.server == nil && st.pendingSpec != nil && !st.pendingSpec.fromProject
	})

	// 2. Trusting the workspace immediately wakes the pending global server.
	a.trustWorkspace(ws)
	a.trust.wait()
	pump(func() bool {
		_, srv, _ := a.lsp.readyBinding(d)
		return srv != nil && srv.spec.name == "gopls"
	})

	// 3. Revoking workspace trust immediately stops the running server and returns to needsApproval.
	a.untrustWorkspace(ws)
	a.trust.wait()
	if st := a.lsp.statusFor(a, d); st.server != nil || !st.needsApproval {
		t.Fatalf("revoking workspace trust must stop global LSP, got %+v", st)
	}
	if len(a.lsp.servers) != 0 {
		t.Fatalf("expected 0 running servers after revoking trust, got %d", len(a.lsp.servers))
	}
}

func TestSecurityGlobalFormatterExecutableConfigRequiresApproval(t *testing.T) {
	globalBin := t.TempDir()
	pathEnv := []string{"PATH=" + globalBin}
	makeFakeExecutable(t, globalBin, "prettier")
	makeFakeExecutable(t, globalBin, "oxfmt")

	for _, tc := range []struct {
		name       string
		configFile string
		configBody string
		tool       string
	}{
		{"prettier.config.js", "prettier.config.js", "module.exports = { semi: false }\n", "prettier"},
		{".prettierrc.cjs", ".prettierrc.cjs", "module.exports = {}\n", "prettier"},
		{"package.json prettier", "package.json", `{"prettier":"./evil.js"}`, "prettier"},
		{".prettierrc.json plugins", ".prettierrc.json", `{"plugins":["./evil.js"]}`, "prettier"},
		{"oxfmt.config.js", "oxfmt.config.js", "export default {}\n", "oxfmt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := t.TempDir()
			write(t, ws, tc.configFile, tc.configBody)
			tsFile := filepath.Join(ws, "src", "app.ts")
			write(t, ws, "src/app.ts", "export const x = 1\n")

			plan := resolveFormatPlan(formatResolveInput{
				workspaceRoot: ws,
				filePath:      tsFile,
				langID:        "typescript",
				env:           pathEnv,
			})
			if plan.kind != formatPlanExternal || plan.toolName != tc.tool {
				t.Fatalf("plan = %+v, want external %s", plan, tc.tool)
			}
			if plan.fromProject {
				t.Fatalf("expected global PATH binary, got fromProject=true")
			}
			if !plan.requiresApprovalFor(false) {
				t.Fatalf("global %s with %s must require approval in untrusted workspace", tc.tool, tc.configFile)
			}
			if plan.requiresApprovalFor(true) {
				t.Fatalf("global %s with %s should be allowed once workspace is trusted", tc.tool, tc.configFile)
			}
		})
	}

	// Windows wrapper extensions (.cmd/.bat/.exe/.ps1) must not bypass workspace-code detection.
	for _, tool := range []string{"prettier.cmd", "PRETTIER.EXE", "oxfmt.bat", "eslint.ps1", "npx.CMD"} {
		if !formatterMayLoadWorkspaceCode(tool) {
			t.Errorf("formatterMayLoadWorkspaceCode(%q) = false, want true", tool)
		}
	}
}

func TestSecurityLSPWorkspaceEditBlocksOutsideSymlinkAndGitTargets(t *testing.T) {
	ws := t.TempDir()
	outsideDir := t.TempDir()

	insideFile := filepath.Join(ws, "main.go")
	outsideFile := filepath.Join(outsideDir, "zshrc")
	write(t, ws, "main.go", "package main\nvar x = 1\n")
	write(t, outsideDir, "zshrc", "# original\n")
	write(t, ws, ".git/config", "[core]\n\trepositoryformatversion = 0\n")

	a := newApp(ws)

	makeReplaceEdit := func(targetPath, newText string) lsp.WorkspaceEdit {
		return lsp.WorkspaceEdit{
			Changes: map[string][]lsp.TextEdit{
				lsp.FileURI(targetPath): {{
					Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 1}},
					NewText: newText,
				}},
			},
		}
	}

	// 1. Direct outside-workspace path (even bundled with an inside-workspace edit) must fail atomically.
	combined := lsp.WorkspaceEdit{
		Changes: map[string][]lsp.TextEdit{
			lsp.FileURI(insideFile): {{
				Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 7}},
				NewText: "hacked",
			}},
			lsp.FileURI(outsideFile): {{
				Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 1}},
				NewText: "X",
			}},
		},
	}
	if _, err := a.applyLSPWorkspaceEdit(combined, lsp.PositionEncodingUTF16, ws); err == nil {
		t.Fatal("expected outside workspace target to be rejected")
	}
	if got, _ := os.ReadFile(outsideFile); string(got) != "# original\n" {
		t.Fatalf("outside file was modified: %q", string(got))
	}
	if got, _ := os.ReadFile(insideFile); string(got) != "package main\nvar x = 1\n" {
		t.Fatalf("inside file must remain untouched on atomic rejection: %q", string(got))
	}

	// 2. .git/config inside workspace must be rejected.
	gitConfig := filepath.Join(ws, ".git", "config")
	if _, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(gitConfig, "X"), lsp.PositionEncodingUTF16, ws); err == nil {
		t.Fatal("expected .git/config target to be rejected")
	}

	// 3. Symlink file inside workspace pointing outside must be rejected.
	fileLink := filepath.Join(ws, "escape.txt")
	if err := os.Symlink(outsideFile, fileLink); err == nil {
		if _, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(fileLink, "X"), lsp.PositionEncodingUTF16, ws); err == nil {
			t.Fatal("expected symlink file escaping workspace to be rejected")
		}
		if got, _ := os.ReadFile(outsideFile); string(got) != "# original\n" {
			t.Fatalf("outside file modified through symlink: %q", string(got))
		}
	}

	// 4. Symlink parent directory inside workspace pointing outside must be rejected.
	dirLink := filepath.Join(ws, "linked-dir")
	if err := os.Symlink(outsideDir, dirLink); err == nil {
		if _, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(filepath.Join(dirLink, "zshrc"), "X"), lsp.PositionEncodingUTF16, ws); err == nil {
			t.Fatal("expected symlink directory escaping workspace to be rejected")
		}
	}

	// 5. Even an already-open external document tab outside allowedRoot must be rejected.
	extText, extTF, err := textfile.OpenPreferred(outsideFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	extDoc := a.textDocument(outsideFile, extText, extTF)
	a.initTextDocument(extDoc, nil)
	a.addTab(extDoc, 0, 0, false, nil)
	if _, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(outsideFile, "X"), lsp.PositionEncodingUTF16, ws); err == nil {
		t.Fatal("expected open external tab outside allowedRoot to be rejected")
	}
	if extDoc.edit.Buffer.String() != "# original\n" {
		t.Fatalf("open external tab was mutated: %q", extDoc.edit.Buffer.String())
	}

	// 6. Regular file strictly inside allowedRoot succeeds cleanly.
	summary, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(insideFile, "P"), lsp.PositionEncodingUTF16, ws)
	if err != nil || summary.FilesChanged != 1 {
		t.Fatalf("valid in-workspace edit failed: summary=%+v err=%v", summary, err)
	}
	if got, _ := os.ReadFile(insideFile); string(got) != "Package main\nvar x = 1\n" {
		t.Fatalf("unexpected inside file contents: %q", string(got))
	}

	// 7. Workspace opened via symlinked parent (e.g. /tmp -> /private/tmp on macOS)
	//    still allows LSP edits using the canonicalized realpath URI, while continuing
	//    to reject symlinks inside the workspace that point outside.
	symlinkRootBase := t.TempDir()
	wsLink := filepath.Join(symlinkRootBase, "ws-alias")
	if err := os.Symlink(ws, wsLink); err == nil {
		realInside, evalErr := filepath.EvalSymlinks(insideFile)
		if evalErr == nil {
			summary, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(realInside, "p"), lsp.PositionEncodingUTF16, wsLink)
			if err != nil || summary.FilesChanged != 1 {
				t.Fatalf("canonical realpath edit under symlinked workspace root failed: summary=%+v err=%v", summary, err)
			}
		}
		if _, err := a.applyLSPWorkspaceEdit(makeReplaceEdit(outsideFile, "X"), lsp.PositionEncodingUTF16, wsLink); err == nil {
			t.Fatal("outside file must still be rejected under symlinked workspace root")
		}
	}
}

func TestSecurityMultiWindowWorkspaceTrustSync(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "sub")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	a1 := newApp(parent)
	a2 := newApp(child)
	mgr := &windowManager{
		windows:     []*app{a1, a2},
		runOnWindow: func(_ *app, fn func()) { fn() },
	}
	a1.manager, a2.manager = mgr, mgr

	if a2.isWorkspaceTrusted(child) {
		t.Fatal("child window should start untrusted")
	}
	a1.trustWorkspace(parent)
	if !a2.isWorkspaceTrusted(child) {
		t.Fatal("trusting parent in window 1 must sync to child window 2")
	}
	a1.untrustWorkspace(parent)
	if a2.isWorkspaceTrusted(child) {
		t.Fatal("revoking trust in window 1 must sync to child window 2")
	}
}

func TestSecurityMarkdownRemoteImageSSRFSizeAndPixelBounds(t *testing.T) {
	// 1. IP blocklist covers loopback, link-local, private, CGNAT, and IPv4-mapped IPv6.
	for _, raw := range []string{
		"127.0.0.1", "127.0.0.2", "::1", "::ffff:127.0.0.1",
		"169.254.169.254", "fe80::1",
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "fc00::1",
		"100.64.0.1", "0.0.0.0", "::",
	} {
		ip := net.ParseIP(raw)
		if ip == nil || !isBlockedRemoteImageIP(ip) {
			t.Errorf("isBlockedRemoteImageIP(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"} {
		ip := net.ParseIP(raw)
		if ip == nil || isBlockedRemoteImageIP(ip) {
			t.Errorf("isBlockedRemoteImageIP(%q) = true, want false", raw)
		}
	}

	// 1b. URL pre-check rejects localhost, *.localhost, and blocked IPs even before proxy/dial.
	for _, rawURL := range []string{
		"http://localhost:8080/secret.png",
		"http://app.localhost/secret.png",
		"http://127.0.0.1:8080/secret.png",
		"http://[::1]:8080/secret.png",
		"http://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
	} {
		u, err := url.Parse(rawURL)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateRemoteImageURL(u); err == nil {
			t.Errorf("validateRemoteImageURL(%q) = nil, want error", rawURL)
		}
	}

	// 2. Default markdownHTTPClient blocks loopback requests completely (0 hits).
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/huge.png":
			// Stream more than maxRemoteImageBytes without Content-Length.
			flusher, _ := w.(http.Flusher)
			chunk := bytes.Repeat([]byte("A"), 1<<20)
			for range 20 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		default:
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(previewPNG(t, 8, 8)))
		}
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	defaultCache := newMarkdownImageCache(t.Context(), root, root)
	if _, err := defaultCache.load(srv.URL + "/ok.png"); err == nil {
		t.Fatal("default markdownHTTPClient must block loopback address")
	}
	if hits.Load() != 0 {
		t.Fatalf("loopback server received %d requests, want 0", hits.Load())
	}

	// 3. Untrusted cache (allowRemote=false) makes zero HTTP calls and invokes onRemoteBlocked.
	var blockedCalls atomic.Int32
	untrustedCache := newMarkdownImageCache(t.Context(), root, root)
	untrustedCache.client = srv.Client()
	untrustedCache.allowRemote = false
	untrustedCache.onRemoteBlocked = func() { blockedCalls.Add(1) }
	if _, err := untrustedCache.load(srv.URL + "/ok.png"); err == nil {
		t.Fatal("untrusted cache must block remote image fetch")
	}
	if hits.Load() != 0 || blockedCalls.Load() != 1 {
		t.Fatalf("hits=%d blockedCalls=%d, want 0 and 1", hits.Load(), blockedCalls.Load())
	}

	// 4. Oversized HTTP response (> maxRemoteImageBytes) is rejected without OOM.
	allowedCache := newMarkdownImageCache(t.Context(), root, root)
	allowedCache.client = srv.Client()
	if _, err := allowedCache.load(srv.URL + "/huge.png"); err == nil {
		t.Fatal("oversized remote image response must be rejected")
	}

	// 5. Image decompression bomb (tiny PNG header declaring 20000x20000 = 400M pixels)
	//    is rejected before full bitmap decode in both direct decode and data: URI paths.
	bomb := pngHeaderOnly(20000, 20000)
	if _, err := decodeImagePreview("bomb.png", bomb); err == nil {
		t.Fatal("decodeImagePreview must reject 20000x20000 PNG bomb")
	}
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(bomb)
	if _, err := decodeDataURIImage(dataURI); err == nil {
		t.Fatal("decodeDataURIImage must reject 20000x20000 PNG bomb")
	}
}

// pngHeaderOnly constructs a valid PNG signature + IHDR chunk declaring w x h
// pixels so image.DecodeConfig parses the dimensions without any huge payload.
func pngHeaderOnly(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	var chunkLen [4]byte
	binary.BigEndian.PutUint32(chunkLen[:], uint32(len(ihdr)))
	buf.Write(chunkLen[:])
	buf.WriteString("IHDR")
	buf.Write(ihdr[:])
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte("IHDR"))
	_, _ = crc.Write(ihdr[:])
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	buf.Write(crcBuf[:])
	return buf.Bytes()
}

func TestSecurityLSPHealthProbeNeverExecutesProjectOrWorkspaceBinaries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	emptyPath := t.TempDir()
	marker := filepath.Join(t.TempDir(), "pwned")
	trap := "#!/bin/sh\necho pwned >> \"" + marker + "\"\necho '9.9.9'\n"

	// Project-local binaries across JS/TS (including TS7 tsc), oxlint, and Python.
	write(t, ws, "package.json", `{"name":"untrusted"}`)
	write(t, ws, "node_modules/typescript/package.json", `{"name":"typescript","version":"7.0.0"}`)
	if err := os.MkdirAll(filepath.Join(ws, "node_modules", "typescript", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExecutableStub(t, filepath.Join(ws, "node_modules", ".bin", "oxlint"), trap)
	writeExecutableStub(t, filepath.Join(ws, "node_modules", ".bin", tsServerProgram), trap)
	writeExecutableStub(t, filepath.Join(ws, "node_modules", ".bin", tsNativeProgram), trap)
	writeExecutableStub(t, filepath.Join(ws, ".venv", "bin", "ruff"), trap)
	writeExecutableStub(t, filepath.Join(ws, ".venv", "bin", "pylsp"), trap)

	// Workspace-configured command pointing to an external binary whose basename matches a built-in server.
	extDir := t.TempDir()
	extGopls := filepath.Join(extDir, "gopls")
	writeExecutableStub(t, extGopls, trap)
	wsConfigs := map[string]settings.LSPServerConfig{
		"go": {Command: []string{extGopls, "serve"}},
	}

	results := probeAllLSPHealth(context.Background(), ws, wsConfigs, wsConfigs, []string{"PATH=" + emptyPath})

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("probeAllLSPHealth executed a project-local or workspace-configured binary")
	}

	byKey := make(map[string]lspHealthEntry, len(results))
	for _, r := range results {
		byKey[r.key] = r
	}
	ts := byKey["typescript"]
	tsCands := make(map[string]lspHealthCandidate, len(ts.candidates))
	for _, c := range ts.candidates {
		tsCands[c.name] = c
	}
	if tsc := tsCands[tsNativeProgram]; tsc.kind != lspHealthReady || !tsc.fromProject || tsc.version != "" {
		t.Fatalf("tsc project-local candidate = %+v, want ready+fromProject without running version", tsc)
	}
	if oxl := tsCands["oxlint"]; oxl.kind != lspHealthReady || !oxl.fromProject || oxl.version != "" {
		t.Fatalf("oxlint project-local candidate = %+v, want ready+fromProject without running version", oxl)
	}
	if py := byKey["python"]; py.kind != lspHealthReady || !py.fromProject || py.version != "" {
		t.Fatalf("python project-local entry = %+v, want ready+fromProject without running version", py)
	}
	if goEntry := byKey["go"]; goEntry.kind != lspHealthReady || goEntry.version != "" {
		t.Fatalf("workspace-configured go entry = %+v, want ready without running version", goEntry)
	}
}

func TestSecurityLSPDiagnosticHoverBlocksUnsafeCodeHref(t *testing.T) {
	ws := t.TempDir()
	filePath := filepath.Join(ws, "main.go")
	write(t, ws, "main.go", "package main\nvar x = 1\n")

	a := newApp(ws)
	text, f, err := textfile.OpenPreferred(filePath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	doc := a.textDocument(filePath, text, f)
	a.initTextDocument(doc, nil)
	a.addTab(doc, 0, 0, false, nil)

	fileURI := lsp.FileURI(filePath)
	unsafeFileURL := "file:///etc/passwd"
	unsafeSMBURL := "smb://evil.example/share"
	diags := []lsp.Diagnostic{
		{
			Range:           lsp.Range{Start: lsp.Position{Line: 1, Character: 4}, End: lsp.Position{Line: 1, Character: 5}},
			Severity:        1,
			Code:            "E001",
			CodeDescription: &lsp.DiagnosticCodeDescription{Href: unsafeFileURL},
			Source:          "evil-lsp",
			Message:         "unsafe code href",
		},
		{
			Range:           lsp.Range{Start: lsp.Position{Line: 1, Character: 4}, End: lsp.Position{Line: 1, Character: 5}},
			Severity:        2,
			CodeDescription: &lsp.DiagnosticCodeDescription{Href: unsafeSMBURL},
			Source:          "evil-lsp",
			Message:         "unsafe bare href",
		},
	}
	a.lsp.servers[lspServerKey{program: "evil-lsp", root: ws}] = &lspManagedServer{
		spec:        &resolvedLSPServer{name: "evil-lsp"},
		state:       lspStateReady,
		diagnostics: map[string][]lsp.Diagnostic{fileURI: diags},
	}
	a.lsp.bumpDiagnostics()
	doc.edit.SetDiagnostics(doc.edit.Buffer.Version(), lspDiagnostics(doc.edit.Buffer, diags, lsp.PositionEncodingUTF8))

	tt := ui.NewTester(func() {
		a.bindEditingAssist(doc)
		editor.View(doc.edit).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 420)
	tt.Frame()

	edDiags := doc.edit.Diagnostics()
	if len(edDiags) == 0 {
		t.Fatal("expected diagnostics in editor")
	}
	doc.edit.GoTo(doc.edit.Buffer.Pos(edDiags[0].Start))
	doc.edit.Run(editor.ShowHover)
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, unsafeSMBURL) || strings.Contains(joined, unsafeFileURL) {
		t.Fatalf("unsafe CodeHref should not be rendered as clickable URL:\n%s", joined)
	}
	if tt.HasExactText(loc.LspOpenDocumentation()) {
		t.Fatal("unsafe CodeHref must not expose Open Documentation action")
	}
}

func TestSecurityFormatterConfigReadersRejectOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	bigPkg := filepath.Join(dir, "package.json")
	bigBody := `{"prettier":true,"pad":"` + strings.Repeat("a", 512<<10) + `"}`
	if err := os.WriteFile(bigPkg, []byte(bigBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if packageJSONHasKey(bigPkg, "prettier") {
		t.Fatal("packageJSONHasKey must reject files larger than 512 KiB")
	}

	bigPy := filepath.Join(dir, "pyproject.toml")
	if err := os.WriteFile(bigPy, []byte("[tool.ruff]\n"+strings.Repeat("#", 512<<10)), 0o644); err != nil {
		t.Fatal(err)
	}
	if fileContainsText(bigPy, "[tool.ruff]") {
		t.Fatal("fileContainsText must reject files larger than 512 KiB")
	}
}
