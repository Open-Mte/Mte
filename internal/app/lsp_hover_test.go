package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/textfile"
)

func TestEditorHoverAutoHidesAndUpdatesOnMove(t *testing.T) {
	root := t.TempDir()
	src := "const alpha = 1\nconst beta = 2\n\n\n"
	write(t, root, "hover.ts", src)

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("hover.ts") })
	click(t, tt, "hover.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "hover.ts" })
	d := a.current()

	alphaStart := strings.Index(src, "alpha")
	alphaEnd := alphaStart + len("alpha")
	betaStart := strings.Index(src, "beta")
	betaEnd := betaStart + len("beta")

	d.edit.OnHover = func(req editor.HoverRequest) {
		hc := d.ensureHoverController()
		byPtr := hc.isPointerHover(d, req.Offset)
		switch {
		case req.Offset >= alphaStart && req.Offset <= alphaEnd:
			d.showManagedHover(alphaStart, alphaEnd, "info: alpha", nil, byPtr, false)
		case req.Offset >= betaStart && req.Offset <= betaEnd:
			d.showManagedHover(betaStart, betaEnd, "info: beta", nil, byPtr, false)
		default:
			if byPtr && hc.mounted && hc.byPointer {
				d.hideManagedHover()
			}
		}
	}
	d.edit.Refresh()
	tt.Frame()

	edBox := a.activeEditor().Bounds()
	pointAt := func(off int) ui.Point {
		r, ok := d.edit.Rect(off)
		if !ok {
			t.Fatalf("missing rect for offset %d", off)
		}
		return ui.Point{X: edBox.X + r.X + 4, Y: edBox.Y + r.Y + r.H/2}
	}

	// 1. Rest pointer on "alpha" -> hover card opens with "info: alpha" within ~300ms.
	tt.MoveTo(pointAt(alphaStart + 1))
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: alpha") {
		t.Fatalf("expected alpha hover card, got texts: %q", tt.Texts())
	}

	// 2. Move pointer to blank area inside the same editor -> hover closes quickly (~120ms).
	blankLineOff := strings.Index(src, "\n\n") + 1
	rBlank, ok := d.edit.Rect(blankLineOff)
	if !ok {
		t.Fatal("missing rect for blank line")
	}
	tt.MoveTo(ui.Point{X: edBox.X + rBlank.X + 80, Y: edBox.Y + rBlank.Y + rBlank.H/2})
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if tt.HasText("info: alpha") {
		t.Fatalf("expected hover card to auto-hide after pointer moved away, still showing: %q", tt.Texts())
	}

	// 3. Open hover on "alpha", then move directly onto "beta" -> old card hides and "info: beta" appears.
	tt.MoveTo(pointAt(alphaStart + 1))
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: alpha") {
		t.Fatalf("expected alpha hover card on second hover, got texts: %q", tt.Texts())
	}

	tt.MoveTo(pointAt(betaStart + 1))
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if tt.HasText("info: alpha") {
		t.Fatalf("expected stale alpha hover to close when resting on beta, got: %q", tt.Texts())
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: beta") {
		t.Fatalf("expected new beta hover after moving from alpha to beta, got texts: %q", tt.Texts())
	}

	// 4. Updating hover content while card is already open refreshes immediately.
	a.lsp.post(func() {
		d.showManagedHover(betaStart, betaEnd, "info: gamma", nil, true, false)
	})
	tt.Frame()
	if !tt.HasText("info: gamma") || tt.HasText("info: beta") {
		t.Fatalf("expected already-open hover card to refresh to gamma, got texts: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestDiagnosticHoverFooterBottomAndQuickFixAnchor(t *testing.T) {
	ws := t.TempDir()
	goPath := filepath.Join(ws, "dock.go")
	src := strings.Join([]string{
		"package app",
		"",
		"",
		"",
		"",
		"",
		"// Dock selections may arrive before the main window exists at launch.",
		"func (a *app) openFromDock(path string) {",
		"\tif path == \"\" {",
		"\t\treturn",
		"\t}",
		"\tif true {",
		"\t\treturn",
		"\t}",
		"}",
		"",
	}, "\n")
	write(t, ws, "dock.go", src)

	a := newApp(ws)
	defer a.lsp.reset(a)

	text, f, err := textfile.OpenPreferred(goPath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(goPath, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)

	nameStart := strings.Index(src, "openFromDock")
	nameEnd := nameStart + len("openFromDock")
	nameLine := strings.Count(src[:nameStart], "\n")
	nameLineStart := strings.LastIndex(src[:nameStart], "\n") + 1
	nameCol := nameStart - nameLineStart

	uri := lsp.FileURI(goPath)
	lspDiag := lsp.Diagnostic{
		Range: lsp.Range{
			Start: lsp.Position{Line: nameLine, Character: nameCol},
			End:   lsp.Position{Line: nameLine, Character: nameCol + len("openFromDock")},
		},
		Severity: 3,
		Code:     "default",
		Source:   "unusedfunc",
		Message:  `method "openFromDock" is unused`,
		Tags:     []int{1},
	}
	srv := &lspManagedServer{
		spec:        &resolvedLSPServer{name: "gopls"},
		state:       lspStateReady,
		session:     &lsp.Session{},
		openDocs:    map[string]*lspOpenDoc{uri: {uri: uri, opened: true}},
		caps:        lsp.ServerCapabilities{CodeAction: true, Hover: true, PositionEncoding: lsp.PositionEncodingUTF8},
		diagnostics: map[string][]lsp.Diagnostic{uri: {lspDiag}},
	}
	defer func() { srv.session = nil }()
	a.lsp.servers[lspServerKey{program: "gopls", root: ws}] = srv
	a.lsp.models[d.textModel] = &lspModelBinding{
		model:  d.textModel,
		path:   goPath,
		uri:    uri,
		langID: "go",
		server: srv,
	}
	a.lsp.bumpDiagnostics()
	d.edit.SetDiagnostics(d.edit.Buffer.Version(), lspDiagnostics(d.edit.Buffer, []lsp.Diagnostic{lspDiag}, lsp.PositionEncodingUTF8))

	tt := ui.NewTester(func() {
		a.bindEditingAssist(d)
		editor.View(d.edit).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 480)
	tt.Frame()

	// Place caret several lines BELOW the diagnostic (like the user's cursor on "return").
	lastReturn := strings.LastIndex(src, "return")
	d.edit.GoTo(d.edit.Buffer.Pos(lastReturn))
	tt.Frame()

	// Open hover on openFromDock with both diagnostic and symbol documentation.
	hoverDoc := "Dock selections may arrive before the main window exists at launch."
	d.showManagedHover(nameStart, nameEnd, "", func() {
		a.renderLSPHoverMarkdown("```go\nfunc (a *app) openFromDock(path string)\n```\n\n" + hoverDoc)
	}, true, false)
	tt.Frame()

	diagRect, ok := tt.Find(`method "openFromDock" is unused  unusedfunc(default)`)
	if !ok {
		t.Fatalf("missing diagnostic text in hover, texts: %q", tt.Texts())
	}
	docRect, ok := tt.Find(hoverDoc)
	if !ok {
		t.Fatalf("missing hover doc text in hover, texts: %q", tt.Texts())
	}
	quickFixRect, ok := tt.Find(loc.LspQuickFix())
	if !ok {
		t.Fatalf("missing Quick Fix button in hover, texts: %q", tt.Texts())
	}
	viewProblemRect, ok := tt.Find(loc.LspViewProblem())
	if !ok {
		t.Fatalf("missing View Problem button in hover, texts: %q", tt.Texts())
	}

	if !(diagRect.Y < docRect.Y && docRect.Y < quickFixRect.Y) {
		t.Fatalf("expected hover vertical order diag(%.1f) < doc(%.1f) < footer Quick Fix(%.1f)", diagRect.Y, docRect.Y, quickFixRect.Y)
	}
	if viewProblemRect.Y != quickFixRect.Y {
		t.Fatalf("expected View Problem (%.1f) and Quick Fix (%.1f) on same footer row", viewProblemRect.Y, quickFixRect.Y)
	}

	// Opening the Quick Fix popup anchored at the diagnostic range must close the
	// hover card and place the popup directly below openFromDock, not at the caret line.
	a.showLSPCodeActionsPopup(d, nameStart, []lspCodeActionCandidate{{
		server: srv,
		action: lsp.CodeAction{Title: `Delete method "openFromDock"`, Kind: "quickfix"},
	}})
	tt.Frame()

	if tt.HasText(hoverDoc) {
		t.Fatalf("expected hover card to close when Quick Fix popup opens, texts: %q", tt.Texts())
	}
	itemRect, ok := tt.Find(`Delete method "openFromDock"`)
	if !ok {
		t.Fatalf("missing Quick Fix popup item, texts: %q", tt.Texts())
	}
	diagLineRect, ok := d.edit.Rect(nameStart)
	if !ok {
		t.Fatal("missing editor rect for diagnostic start")
	}
	caretLineRect, ok := d.edit.Rect(lastReturn)
	if !ok {
		t.Fatal("missing editor rect for caret line")
	}
	// Popup item should sit right below openFromDock and well above the caret line.
	if itemRect.Y <= diagLineRect.Y || itemRect.Y >= caretLineRect.Y {
		t.Fatalf("expected Quick Fix popup Y=%.1f directly below diagnostic line (%.1f) and above caret line (%.1f)",
			itemRect.Y, diagLineRect.Y, caretLineRect.Y)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestHoverQuickFixRequestsDiagnosticRangeAndOnlyQuickFix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	reqLog := filepath.Join(ws, "codeaction_req.json")
	write(t, ws, "go.mod", "module demo\n")
	goPath := filepath.Join(ws, "dock.go")
	src := strings.Join([]string{
		"package demo",
		"",
		"func openFromDock() {",
		"\tif true {",
		"\t\treturn",
		"\t}",
		"}",
		"",
	}, "\n")
	write(t, ws, "dock.go", src)

	writeExecutableStub(t, filepath.Join(binDir, "gopls"),
		"#!/bin/sh\nMTE_HOVER_QF_LSP=1 MTE_QF_REQ_LOG=\""+reqLog+"\" exec \""+os.Args[0]+"\" -test.run=TestHoverQuickFixLSPHelperProcess\n")

	a := newApp(ws)
	a.trustWorkspace(ws)
	events := make(chan func(), 128)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.envFunc = func() []string { return []string{"PATH=" + binDir} }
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
				t.Fatal("timed out waiting for hover Quick Fix LSP condition")
			}
		}
	}

	text, f, err := textfile.OpenPreferred(goPath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(goPath, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)
	a.lsp.reconcile(a)

	pump(func() bool {
		st := a.lsp.statusFor(a, d)
		return st.server != nil && st.state == lspStateReady && len(d.edit.Diagnostics()) == 1
	})

	// Put caret on line 4 ("return"), far from diagnostic on line 2 ("openFromDock").
	retOff := strings.Index(src, "return")
	d.edit.GoTo(d.edit.Buffer.Pos(retOff))

	tt := ui.NewTester(func() {
		a.bindEditingAssist(d)
		editor.View(d.edit).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 420)
	tt.Frame()

	nameStart := strings.Index(src, "openFromDock")
	nameEnd := nameStart + len("openFromDock")
	d.showManagedHover(nameStart, nameEnd, "func openFromDock()", nil, true, false)
	tt.Frame()

	if err := tt.Click(loc.LspQuickFix()); err != nil {
		t.Fatalf("click Quick Fix in hover: %v", err)
	}

	pump(func() bool { return a.picker.Peek() != nil })
	p := a.picker.Peek()
	if len(p.items) != 1 || p.items[0].Title != `Delete function "openFromDock"` {
		t.Fatalf("unexpected Quick Fix items: %+v", p.items)
	}

	raw, err := os.ReadFile(reqLog)
	if err != nil {
		t.Fatalf("read logged codeAction request: %v", err)
	}
	var params lsp.CodeActionParams
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("unmarshal codeAction params: %v (%s)", err, string(raw))
	}
	if params.Range.Start.Line != 2 || params.Range.Start.Character != 5 || params.Range.End.Character != 17 {
		t.Fatalf("codeAction range = %+v, want line 2 cols 5..17", params.Range)
	}
	if len(params.Context.Only) != 1 || params.Context.Only[0] != "quickfix" {
		t.Fatalf("codeAction context.only = %+v, want [quickfix]", params.Context.Only)
	}
	if len(params.Context.Diagnostics) != 1 {
		t.Fatalf("codeAction context.diagnostics = %+v, want 1 diagnostic", params.Context.Diagnostics)
	}
	gotDiag := params.Context.Diagnostics[0]
	if len(gotDiag.Tags) != 1 || gotDiag.Tags[0] != 1 {
		t.Fatalf("codeAction diagnostic tags = %+v, want [1]", gotDiag.Tags)
	}
	if string(gotDiag.Data) != `{"analyzer":"unusedfunc"}` {
		t.Fatalf("codeAction diagnostic data = %s, want {\"analyzer\":\"unusedfunc\"}", string(gotDiag.Data))
	}
}

func TestHoverQuickFixLSPHelperProcess(t *testing.T) {
	if os.Getenv("MTE_HOVER_QF_LSP") != "1" {
		return
	}
	reqLog := os.Getenv("MTE_QF_REQ_LOG")
	type envelope struct {
		JSONRPC string           `json:"jsonrpc"`
		ID      *json.RawMessage `json:"id,omitempty"`
		Method  string           `json:"method,omitempty"`
		Params  json.RawMessage  `json:"params,omitempty"`
		Result  json.RawMessage  `json:"result,omitempty"`
	}
	writeMsg := func(msg envelope) {
		b, _ := json.Marshal(msg)
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	readMsg := func(r *bufio.Reader) ([]byte, error) {
		length := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				length, _ = strconv.Atoi(strings.TrimSpace(line[len("content-length:"):]))
			}
		}
		buf := make([]byte, length)
		_, err := io.ReadFull(r, buf)
		return buf, err
	}

	r := bufio.NewReader(os.Stdin)
	for {
		raw, err := readMsg(r)
		if err != nil {
			os.Exit(0)
		}
		var msg envelope
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			res, _ := json.Marshal(map[string]any{
				"capabilities": map[string]any{
					"positionEncoding":   "utf-8",
					"textDocumentSync":   1,
					"hoverProvider":      true,
					"codeActionProvider": true,
				},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			diagParams, _ := json.Marshal(map[string]any{
				"uri": p.TextDocument.URI,
				"diagnostics": []map[string]any{{
					"range": map[string]any{
						"start": map[string]int{"line": 2, "character": 5},
						"end":   map[string]int{"line": 2, "character": 17},
					},
					"severity": 3,
					"code":     "default",
					"source":   "unusedfunc",
					"message":  `function "openFromDock" is unused`,
					"tags":     []int{1},
					"data":     map[string]string{"analyzer": "unusedfunc"},
				}},
			})
			writeMsg(envelope{JSONRPC: "2.0", Method: "textDocument/publishDiagnostics", Params: diagParams})
		case "textDocument/codeAction":
			if reqLog != "" {
				_ = os.WriteFile(reqLog, msg.Params, 0o600)
			}
			var p lsp.CodeActionParams
			_ = json.Unmarshal(msg.Params, &p)
			var actions []map[string]any
			if len(p.Context.Diagnostics) > 0 {
				actions = append(actions, map[string]any{
					"title": `Delete function "openFromDock"`,
					"kind":  "quickfix",
				})
			}
			if len(p.Context.Only) == 0 {
				actions = append(actions, map[string]any{
					"title": "Browse arm64 assembly",
					"kind":  "source.assembly",
				})
			}
			res, _ := json.Marshal(actions)
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}
