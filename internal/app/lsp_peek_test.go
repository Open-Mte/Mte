package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

func TestLSPPeekInlinePreviewSwitchAndOpen(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.ts", "const x: Promise<number> = Promise.resolve(1)\nconsole.log(x)\n")
	write(t, root, "lib.es5.d.ts", "// es5\ninterface Promise<T> {\n  then(): void\n}\n")
	write(t, root, "lib.es2018.promise.d.ts", "// es2018\ninterface Promise<T> {\n  finally(): Promise<T>\n}\n")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("main.ts") })
	click(t, tt, "main.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "main.ts" })
	d := a.current()

	libES5 := filepath.Join(root, "lib.es5.d.ts")
	libES2018 := filepath.Join(root, "lib.es2018.promise.d.ts")
	locs := []lsp.Location{
		{
			URI: lsp.FileURI(libES5),
			Range: lsp.Range{
				Start: lsp.Position{Line: 1, Character: 10},
				End:   lsp.Position{Line: 1, Character: 17},
			},
		},
		{
			URI: lsp.FileURI(libES2018),
			Range: lsp.Range{
				Start: lsp.Position{Line: 1, Character: 10},
				End:   lsp.Position{Line: 1, Character: 17},
			},
		},
	}

	targets, preloaded := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, a.openFileSnapshots(), a.registry(), a.lsp.peekCache)
	if len(targets) != 2 {
		t.Fatalf("expected 2 peek targets, got %d", len(targets))
	}
	if targets[0].snippet != "interface Promise<T> {" || targets[0].snippet[targets[0].matchStart:targets[0].matchEnd] != "Promise" {
		t.Fatalf("unexpected first snippet/highlight: %+v", targets[0])
	}
	if !targets[0].hasOffsets || targets[0].endOff <= targets[0].startOff {
		t.Fatalf("expected precomputed highlight offsets, got %+v", targets[0])
	}

	// Default mode is "peek": opens inline block below line 0.
	a.presentLSPLocations(d, 0, lspPeekDefinitions, gotoMultipleDefinitions, targets, preloaded)
	tt.Frame()
	if d.lspPeek == nil {
		t.Fatal("expected inline LSP peek to open")
	}
	if len(d.edit.Blocks()) == 0 {
		t.Fatal("expected editor block for inline LSP peek")
	}
	if !tt.HasText("lib.es5.d.ts") || !tt.HasText("lib.es2018.promise.d.ts") {
		t.Fatalf("expected both definition files in peek tree, got texts: %q", tt.Texts())
	}
	previewState := d.lspPeek.preview
	firstBuf := previewState.Buffer
	if !strings.Contains(firstBuf.String(), "// es5") {
		t.Fatalf("expected es5 preview loaded first, got %q", firstBuf.String())
	}
	if lang := firstBuf.Language(); lang != nil {
		if _, isTS := lang.Tokenizer.(editor.HighlighterFunc); isTS {
			t.Fatal("expected lightweight line tokenizer for peek preview, not full Tree-sitter HighlighterFunc")
		}
	}

	// Stepping to the next location swaps Buffer in place on the same editor.State.
	click(t, tt, loc.LspPeekNext())
	tt.Frame()
	if d.lspPeek.activeIndex.Peek() != 1 {
		t.Fatalf("activeIndex = %d, want 1", d.lspPeek.activeIndex.Peek())
	}
	if d.lspPeek.preview != previewState {
		t.Fatal("expected persistent preview editor.State across file switches")
	}
	if !strings.Contains(d.lspPeek.preview.Buffer.String(), "// es2018") {
		t.Fatalf("expected es2018 preview after stepping next, got %q", d.lspPeek.preview.Buffer.String())
	}

	// Pressing Escape closes the inline peek and removes the editor block.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.lspPeek != nil || len(d.edit.Blocks()) != 0 {
		t.Fatalf("expected Escape to close peek, peek=%v blocks=%d", d.lspPeek, len(d.edit.Blocks()))
	}

	// Rebuilding locations reuses cached Buffer from cross-peek LRU cache.
	targets2, preloaded2 := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, a.openFileSnapshots(), a.registry(), a.lsp.peekCache)
	if preloaded2[pathutil.Spelling(libES5)] != firstBuf {
		t.Fatal("expected cross-peek LRU cache to reuse existing Buffer for unchanged disk file")
	}

	// Re-open peek and activate second result to jump to lib.es2018.promise.d.ts.
	a.presentLSPLocations(d, 0, lspPeekDefinitions, gotoMultipleDefinitions, targets2, preloaded2)
	tt.Frame()
	click(t, tt, loc.LspPeekNext())
	tt.Frame()
	click(t, tt, loc.LspPeekOpenInEditor())
	until(t, tt, func() bool { return a.current() != nil && pathutil.Same(a.current().path, libES2018) })
	if d.lspPeek != nil {
		t.Fatal("expected peek to close after opening location")
	}
	if got := a.current().edit.CursorPos().Line; got != 1 {
		t.Fatalf("opened line = %d, want 1", got)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestLSPGotoMultipleLocationModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.ts", "const x = foo()\n")
	write(t, root, "a.ts", "export function foo() { return 1 }\n")
	write(t, root, "b.ts", "export function foo() { return 2 }\n")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("main.ts") })
	click(t, tt, "main.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "main.ts" })
	mainDoc := a.current()

	fileA := filepath.Join(root, "a.ts")
	fileB := filepath.Join(root, "b.ts")
	locs := []lsp.Location{
		{URI: lsp.FileURI(fileA), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 16}, End: lsp.Position{Line: 0, Character: 19}}},
		{URI: lsp.FileURI(fileB), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 16}, End: lsp.Position{Line: 0, Character: 19}}},
	}
	targets, preloaded := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, a.openFileSnapshots(), a.registry(), a.lsp.peekCache)

	// Mode "goto": jumps straight to first target without opening peek.
	a.lsp.post(func() {
		a.changePreference(userScope, gotoMultipleDefinitions, "goto")
		a.presentLSPLocations(mainDoc, 0, lspPeekDefinitions, gotoMultipleDefinitions, targets, preloaded)
	})
	until(t, tt, func() bool { return a.current() != nil && pathutil.Same(a.current().path, fileA) })
	if mainDoc.lspPeek != nil || a.current().lspPeek != nil {
		t.Fatal("goto mode must not open inline peek")
	}

	// Mode "gotoAndPeek": jumps to first target AND opens inline peek there.
	click(t, tt, "main.ts")
	until(t, tt, func() bool { return a.current() == mainDoc })
	a.lsp.post(func() {
		a.changePreference(userScope, gotoMultipleTypeDefinitions, "gotoAndPeek")
		a.presentLSPLocations(mainDoc, 0, lspPeekTypeDefinitions, gotoMultipleTypeDefinitions, targets, preloaded)
	})
	until(t, tt, func() bool {
		cur := a.current()
		return cur != nil && pathutil.Same(cur.path, fileA) && cur.lspPeek != nil
	})
	if got := a.current().lspPeek.kind; got != lspPeekTypeDefinitions {
		t.Fatalf("peek kind = %v, want type definitions", got)
	}
	a.lsp.post(func() { a.closeLSPPeek(a.current()) })
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestBuildLSPPeekLocationsDeduplicatesAndHandlesCJK(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "cn.ts")
	write(t, root, "cn.ts", "  const 值 = Promise.resolve(1)\n")
	// UTF-16 offset of "Promise" in "  const 值 = Promise.resolve(1)":
	// "  const " (8) + "值" (1) + " = " (3) = 12.
	locs := []lsp.Location{
		{URI: lsp.FileURI(path), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 12}, End: lsp.Position{Line: 0, Character: 19}}},
		{URI: lsp.FileURI(path), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 12}, End: lsp.Position{Line: 0, Character: 19}}},
	}
	targets, _ := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, nil, nil, nil)
	if len(targets) != 1 {
		t.Fatalf("expected duplicate location collapsed, got %d", len(targets))
	}
	got := targets[0]
	if got.col != 13 {
		t.Fatalf("col = %d, want 13", got.col)
	}
	if got.snippet[got.matchStart:got.matchEnd] != "Promise" {
		t.Fatalf("highlight = %q in %q, want Promise", got.snippet[got.matchStart:got.matchEnd], got.snippet)
	}
}

func TestLSPPeekScrollDoesNotPassThroughToHostEditor(t *testing.T) {
	root := t.TempDir()
	var hostLines strings.Builder
	for i := 0; i < 120; i++ {
		hostLines.WriteString("const line = takeLatest()\n")
	}
	write(t, root, "host.ts", hostLines.String())

	var refLines strings.Builder
	for i := 0; i < 60; i++ {
		refLines.WriteString("const refItem = takeLatest()\n")
	}
	write(t, root, "refs.ts", refLines.String())

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("host.ts") })
	click(t, tt, "host.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "host.ts" })
	d := a.current()

	refsPath := filepath.Join(root, "refs.ts")
	locs := make([]lsp.Location, 0, 30)
	for i := 0; i < 30; i++ {
		locs = append(locs, lsp.Location{
			URI: lsp.FileURI(refsPath),
			Range: lsp.Range{
				Start: lsp.Position{Line: i, Character: 16},
				End:   lsp.Position{Line: i, Character: 26},
			},
		})
	}
	targets, preloaded := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, a.openFileSnapshots(), a.registry(), a.lsp.peekCache)
	a.presentLSPLocations(d, 2, lspPeekReferences, gotoMultipleReferences, targets, preloaded)
	tt.Frame()
	if d.lspPeek == nil {
		t.Fatal("expected inline peek to open")
	}

	hostBefore := d.edit.ScrollY()

	// Locate a visible row inside the right-hand references tree and scroll inside it.
	rowRect, ok := tt.Find(":5")
	if !ok {
		t.Fatalf("could not find initial reference row :5 in peek tree")
	}
	treePoint := rowRect.Center()
	for i := 0; i < 8; i++ {
		tt.Scroll(treePoint, 0, 120)
		tt.Frame()
	}
	if got := d.edit.ScrollY(); got != hostBefore {
		t.Fatalf("scrolling inside peek references tree leaked to host editor: ScrollY changed from %v to %v", hostBefore, got)
	}
	if !tt.HasText(":25") && !tt.HasText(":26") && !tt.HasText(":27") && !tt.HasText(":28") && !tt.HasText(":29") && !tt.HasText(":30") {
		t.Fatalf("expected peek references tree to scroll to lower rows, visible texts: %q", tt.Texts())
	}

	// Overscrolling further past the bottom of the tree still must not scroll the host editor.
	for i := 0; i < 4; i++ {
		tt.Scroll(treePoint, 0, 300)
		tt.Frame()
	}
	if got := d.edit.ScrollY(); got != hostBefore {
		t.Fatalf("overscrolling peek references tree leaked to host editor: ScrollY changed from %v to %v", hostBefore, got)
	}

	// Scrolling inside the left preview pane scrolls preview, and overscrolling stays contained.
	peekRect, ok := tt.Find(d.lspPeek.titleSummary())
	if !ok {
		t.Fatalf("could not find peek block %q", d.lspPeek.titleSummary())
	}
	previewPoint := ui.Point{X: peekRect.X + 120, Y: peekRect.Center().Y}
	previewBefore := d.lspPeek.preview.ScrollY()
	tt.Scroll(previewPoint, 0, 120)
	tt.Frame()
	if d.lspPeek.preview.ScrollY() <= previewBefore {
		t.Fatalf("expected preview editor to scroll down: before=%v after=%v", previewBefore, d.lspPeek.preview.ScrollY())
	}
	if got := d.edit.ScrollY(); got != hostBefore {
		t.Fatalf("scrolling inside peek preview leaked to host editor: ScrollY changed from %v to %v", hostBefore, got)
	}
	for i := 0; i < 20; i++ {
		tt.Scroll(previewPoint, 0, 300)
		tt.Frame()
	}
	if got := d.edit.ScrollY(); got != hostBefore {
		t.Fatalf("overscrolling peek preview leaked to host editor: ScrollY changed from %v to %v", hostBefore, got)
	}

	// Scrolling outside the peek block (above the peek header) still scrolls the host editor normally.
	outsidePoint := ui.Point{X: previewPoint.X, Y: max(peekRect.Y-20, 10)}
	tt.Scroll(outsidePoint, 0, 120)
	tt.Frame()
	if d.edit.ScrollY() <= hostBefore {
		t.Fatalf("expected scrolling outside peek block to scroll host editor: before=%v after=%v", hostBefore, d.edit.ScrollY())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestLSPDefinitionAtOriginAndReferenceShortcuts(t *testing.T) {
	root := t.TempDir()
	mainPath := filepath.Join(root, "main.ts")
	otherPath := filepath.Join(root, "other.ts")
	src := "export const takeLatest = () => 1\nconst x = takeLatest()\n"
	buf := editor.NewBuffer(src)
	snap := buf.Snapshot()
	defOff := strings.Index(src, "takeLatest")
	usageOff := strings.LastIndex(src, "takeLatest")

	sameTarget := []lspPeekLocation{{
		path: mainPath, line: 1, col: 14,
		startOff: defOff, endOff: defOff + len("takeLatest"), hasOffsets: true,
	}}
	if !isDefinitionAtOrigin(mainPath, snap, defOff+4, sameTarget) {
		t.Fatal("expected offset inside definition identifier to match origin")
	}
	if isDefinitionAtOrigin(mainPath, snap, usageOff+2, sameTarget) {
		t.Fatal("expected usage offset on another line not to match definition origin")
	}
	if isDefinitionAtOrigin(otherPath, snap, defOff+4, sameTarget) {
		t.Fatal("expected target in different file not to match origin")
	}
	zeroWidth := []lspPeekLocation{{
		path: mainPath, line: 1, col: 14,
		startOff: defOff, endOff: defOff, hasOffsets: true,
	}}
	if !isDefinitionAtOrigin(mainPath, snap, defOff+5, zeroWidth) {
		t.Fatal("expected zero-width definition at identifier start to match origin on same word")
	}
	multiTargets := append(sameTarget, lspPeekLocation{path: otherPath, line: 1, col: 1})
	if isDefinitionAtOrigin(mainPath, snap, defOff+4, multiTargets) {
		t.Fatal("expected multiple definitions including another file not to be treated as same origin")
	}

	// Both Shift+F12 (Go to References) and Alt+Shift+F12 (Find All References) map to workbench.lsp.references.
	a := newApp(root)
	if got := a.keys.global[keyOf(ui.Shift, ui.KeyF12)]; got != "workbench.lsp.references" {
		t.Fatalf("Shift+F12 = %q, want workbench.lsp.references", got)
	}
	if got := a.keys.global[keyOf(ui.Shift|ui.Alt, ui.KeyF12)]; got != "workbench.lsp.references" {
		t.Fatalf("Alt+Shift+F12 = %q, want workbench.lsp.references", got)
	}
}

func TestLSPPeekHeaderUpdatesImmediatelyOnSwitch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.ts", "const p: Promise<number> = Promise.resolve(1)\n")
	write(t, root, filepath.Join("types", "lib.es5.d.ts"), "interface Promise<T> { then(): void }\n")
	write(t, root, filepath.Join("types", "lib.es2015.promise.d.ts"), "declare var Promise: PromiseConstructor\n")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("main.ts") })
	click(t, tt, "main.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "main.ts" })
	d := a.current()

	f1 := filepath.Join(root, "types", "lib.es5.d.ts")
	f2 := filepath.Join(root, "types", "lib.es2015.promise.d.ts")
	locs := []lsp.Location{
		{URI: lsp.FileURI(f1), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 10}, End: lsp.Position{Line: 0, Character: 17}}},
		{URI: lsp.FileURI(f2), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 12}, End: lsp.Position{Line: 0, Character: 19}}},
	}
	targets, preloaded := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, a.openFileSnapshots(), a.registry(), a.lsp.peekCache)
	a.presentLSPLocations(d, 0, lspPeekDefinitions, gotoMultipleDefinitions, targets, preloaded)
	tt.Frame()

	// "types" is collapsed in the explorer sidebar, so tt.Find matches the Peek header first.
	nextBtnRect, ok := tt.Find(loc.LspPeekNext())
	if !ok {
		t.Fatal("missing peek next button")
	}
	h1, ok := tt.Find("lib.es5.d.ts")
	if !ok || h1.W <= 0 || h1.H <= 0 || h1.Y > nextBtnRect.Y+nextBtnRect.H {
		t.Fatalf("expected initial peek header laid out on header row (btn=%+v), got ok=%v rect=%+v", nextBtnRect, ok, h1)
	}

	// Switching via tree selection or next button must lay out the updated header immediately on the next frame.
	click(t, tt, loc.LspPeekNext())
	tt.Frame()
	h2, ok := tt.Find("lib.es2015.promise.d.ts")
	if !ok || h2.W <= 0 || h2.H <= 0 || h2.Y != h1.Y {
		t.Fatalf("expected updated peek header laid out immediately on header row (want Y=%v), got ok=%v rect=%+v", h1.Y, ok, h2)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
