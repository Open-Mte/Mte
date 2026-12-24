package app

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

func TestSearchResultSnippetWidths(t *testing.T) {
	var c *ui.Context
	tt := ui.NewTester(func() { c = ui.Current() }, 520, 100)
	defer tt.Close()
	// At a 190px sidebar width, a two-digit line and the action leave
	// about 100px for text. A long prefix must yield to both words.
	const prefix = "…very_long_变量名[0].Price < "
	defP := defaultPaletteFor(mygo.ThemeSystem)
	shortPair := []ui.Span{{Text: "items", Style: defP.resultRemoved}, {Text: "products", Style: defP.resultAdded}}
	narrow := max(float32(100), float32(math.Ceil(float64(c.ShapeRichText(shortPair, resultFont, 0).Width)))+2)
	for _, tc := range []struct {
		old, next       string
		cutOld, cutNext bool
	}{
		{"items", "products", false, false},
		{"items", "availableProductsAndExtras", false, true},
		{"availableProductsAndExtras", "items", true, false},
		{"原始变量名称和其他内容", "替换后的新变量名称", true, true},
	} {
		m := workspace.ContentMatch{Text: prefix + tc.old + " [i].Price", Start: len(prefix), End: len(prefix) + len(tc.old)}
		for _, width := range []float32{narrow, 162} {
			spans := resultSpans(c, defP, m, resultChange{tc.next, true}, width)
			first := 0
			if strings.HasPrefix(spans[0].Text, "…") {
				first++
			}
			pair := spans[first : first+2]
			if w := c.ShapeRichText(spans[:first+2], resultFont, 0).Width; w > width {
				t.Fatalf("pair needs %vpx of %vpx: %q %q", w, width, pair[0].Text, pair[1].Text)
			}
			// Check visual separation even though the spans share a text node.
			bare := c.ShapeText(pair[0].Text, resultFont, 0).Width + c.ShapeText(pair[1].Text, resultFont, 0).Width
			if c.ShapeRichText(pair, resultFont, 0).Width <= bare {
				t.Fatal("no gap between the original and replacement")
			}
			check := func(value, want string, cut bool) {
				t.Helper()
				head, clipped := strings.CutSuffix(value, "…")
				if clipped != cut || head == "" || !strings.HasPrefix(want, head) || !cut && value != want {
					t.Fatalf("width %v: got %q for %q (expect clipped: %t)", width, value, want, cut)
				}
			}
			check(pair[0].Text, tc.old, tc.cutOld)
			check(pair[1].Text, tc.next, tc.cutNext)
		}
	}
}

func TestSearchResultSnippetTooltip(t *testing.T) {
	root := t.TempDir()
	const source = "func InStock(items []Product)"
	write(t, root, "a.go", source)
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("items")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	click(t, tt, loc.CmdReplace())
	tt.Type("products")
	for _, width := range []float32{190, 252, 520} {
		a.width.Set(width)
		tt.Frame()
		tt.Frame()
		if !tt.HasText("itemsproducts") || !tt.HasExactText(":1") || !tt.HasExactText(loc.SearchReplaceOne()) {
			t.Fatalf("incomplete row at %vpx: %v", width, tt.Texts())
		}
	}

	a.width.Set(190)
	for _, repl := range []string{"availableProductsAndExtras", "items", ""} {
		a.searchOptions.replace.Set(repl)
		tt.Frame()
		tt.Frame()
		row, ok := tt.AccessNamed("a.go:1:14 " + source)
		want := "a.go:1:14\n" + source
		if repl != "items" {
			want += "\n→ " + strings.Replace(source, "items", repl, 1)
		}
		if !ok || row.Description != want {
			t.Fatalf("tooltip %q, want %q", row.Description, want)
		}
	}
}
