package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func waitSearch(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	tt.Advance(150 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText(text) })
}

func TestSidebarSearchToolbarLayout(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	for _, width := range []float32{190, 252, 520} {
		a.width.Set(width)
		tt.Frame()
		var prev ui.Rect
		for i, label := range []string{"刷新搜索结果", "清除搜索结果", "全部折叠", "更多搜索操作"} {
			b, ok := tt.Find(label)
			if !ok || b.W != 22 || b.H != 22 {
				t.Fatalf("sidebar %v: expected a 22×22 button for %q, got %v", width, label, b)
			}
			if i > 0 && (b.Y != prev.Y || b.X != prev.X+prev.W+4) {
				t.Fatalf("sidebar %v: %q at %v misaligned with %v", width, label, b, prev)
			}
			prev = b
		}
		if details, ok := tt.Find("切换搜索详细信息"); !ok || details.Center().X != prev.Center().X {
			t.Fatalf("sidebar %v: more actions %v and search details %v are misaligned", width, prev, details)
		}
	}
	click(t, tt, loc.SearchDetails())
	for _, width := range []float32{190, 252, 520} {
		a.width.Set(width)
		tt.Frame()
		more, ok := tt.Find("更多搜索操作")
		if !ok {
			t.Fatalf("sidebar %v: missing more actions button", width)
		}
		details, ok := tt.Find(loc.SearchDetails())
		if !ok || details.Center().X != more.Center().X {
			t.Fatalf("sidebar %v: more actions %v and search details %v are misaligned with details open", width, more, details)
		}
		label, ok := tt.Find(loc.SearchIncludes())
		if !ok {
			t.Fatalf("sidebar %v: missing include label", width)
		}
		input, ok := tt.AccessByRole(ui.RoleTextField, loc.SearchIncludes())
		if !ok {
			t.Fatalf("sidebar %v: missing include input", width)
		}
		if label == input.Bounds {
			t.Fatalf("sidebar %v: expected include label before include input, both %v", width, label)
		}
		if label.Center().Y != details.Center().Y || label.X+label.W > details.X {
			t.Fatalf("sidebar %v: include label %v should share a row with details toggle %v", width, label, details)
		}
		if label.Y+label.H > input.Bounds.Y {
			t.Fatalf("sidebar %v: include label %v overlaps include input %v", width, label, input.Bounds)
		}
	}
	a.searchOptions.folder.Set("src")
	tt.Frame()
	details, _ := tt.Find(loc.SearchDetails())
	folder, ok := tt.Find("src")
	label, okLabel := tt.Find(loc.SearchIncludes())
	if !ok || !okLabel || folder.Center().Y != details.Center().Y || label.Y < details.Y+details.H {
		t.Fatalf("folder filter %v, details %v, and include label %v should stack cleanly", folder, details, label)
	}
	click(t, tt, loc.SearchClearFolder())
	details, _ = tt.Find(loc.SearchDetails())
	label, okLabel = tt.Find(loc.SearchIncludes())
	if !okLabel || label.Center().Y != details.Center().Y {
		t.Fatalf("clearing folder should return include label %v to details row %v", label, details)
	}
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked signal reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("static effects: %v", got)
	}
}

func TestSidebarSearchGroupsAndKeyboard(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "前 cat cat\n")
	write(t, root, "src/b.txt", "cats CAT\n")
	a, tt := testApp(t, root)
	click(t, tt, "搜索")
	if !tt.Focused("搜索关键词") || tt.HasExactText("文件名") || tt.HasExactText("文件内容") || tt.HasExactText("输入关键词搜索文件内容") {
		t.Fatal(tt.Texts())
	}
	tt.Type("cat")
	waitSearch(t, tt, "2 个文件中有 4 个结果")
	click(t, tt, "全部折叠")
	if tt.HasText("前 cat") || !tt.HasExactText("a.txt") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "全部展开")
	click(t, tt, "区分大小写")
	waitSearch(t, tt, "2 个文件中有 3 个结果")
	click(t, tt, "全字匹配")
	waitSearch(t, tt, "1 个文件中有 2 个结果")
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.title() != "a.txt" || d.edit.CursorPos() != (editor.Pos{Col: len("前 cat ")}) {
		t.Fatal(d.title(), d.edit.CursorPos(), tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	click(t, tt, "清除搜索结果")
	if a.query.Peek() != "" || tt.HasExactText("a.txt:1:3 前 cat cat") || !tt.Focused("搜索关键词") {
		t.Fatal(tt.Texts())
	}
}

func TestSidebarSearchFiltersAndModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/a.go", "item1")
	write(t, root, "src/b.go", "item2")
	write(t, root, "readme.md", "item3")
	a, tt := testApp(t, root)
	openPreferenceFile(t, a, tt, "readme.md")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	click(t, tt, "使用正则表达式")
	tt.Type("item[")
	waitSearch(t, tt, "正则表达式无效")
	tt.Type("0-9]")
	waitSearch(t, tt, "3 个文件中有 3 个结果")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	click(t, tt, "仅在打开的编辑器中搜索")
	waitSearch(t, tt, "1 个文件中有 1 个结果")
	click(t, tt, "仅在打开的编辑器中搜索")
	click(t, tt, "要包含的文件")
	tt.Type("*.go")
	waitSearch(t, tt, "2 个文件中有 2 个结果")
	click(t, tt, "要排除的文件")
	tt.Type("a.go")
	waitSearch(t, tt, "1 个文件中有 1 个结果")
	if !tt.HasExactText("b.go") || tt.HasExactText("a.go:1:1 item1") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "更多搜索操作")
	chooseMenuItem(t, tt, "按文件名或路径搜索")
	tt.Type("src/a")
	waitSearch(t, tt, "1 条结果")
	if !tt.HasExactText("a.go") || a.mode.Peek() != 0 {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Key(0, ui.KeyEscape)
	if a.mode.Peek() != 1 || a.query.Peek() != "src/a" || a.searchOptions.view.results.Peek().pending {
		t.Fatal(tt.Texts())
	}
}

func TestSidebarSearchReplaceAndUndo(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file.txt", "red red")
	a, tt := testApp(t, root)
	tt.SetLocale("en")
	defer tt.SetLocale("")
	tt.Resize(740, 430)
	a.width.Set(190)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, "2 results in 1 file")
	click(t, tt, "Replace")
	tt.Type("blue")
	click(t, tt, "Replace All")
	click(t, tt, "Cancel")
	if len(a.tabs.Peek()) != 0 || a.searchOptions.confirm.Peek() != nil || a.searchOptions.preview.Peek() != nil {
		t.Fatal("cancel opened editors")
	}
	click(t, tt, "Replace All")
	waitReplacementReady(t, tt)
	click(t, tt, loc.CmdReplace())
	until(t, tt, func() bool { return a.current() != nil && !a.searchOptions.busy.Peek() })
	d := a.current()
	if d.edit.Buffer.String() != "blue blue" || !d.modified() {
		t.Fatal(tt.Texts())
	}
	checkBytes(t, d, "red red")
	waitSearch(t, tt, "No results found")
	d.edit.Run(editor.Undo)
	waitSearch(t, tt, "2 results in 1 file")
	if d.edit.Buffer.String() != "red red" || d.modified() {
		t.Fatal(d.edit.Buffer.String())
	}
}

func TestSidebarSearchLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file.txt", strings.Repeat("x", resultLimit+1))
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("x")
	tt.Advance(150 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasText("仅显示前 300") })
	if b, ok := tt.AccessByRole(ui.RoleButton, "全部替换"); !ok || !b.Disabled || a.current() != nil {
		t.Fatal("partial replace all enabled")
	}
}

func TestSidebarReplaceSelection(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "red red")
	write(t, root, "b.txt", "red")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, "2 个文件中有 3 个结果")
	click(t, tt, "替换此匹配项")
	waitSearch(t, tt, "2 个文件中有 2 个结果")
	d := a.current()
	if a.searchOptions.confirm.Peek() != nil || d == nil || d.title() != "a.txt" || d.edit.Buffer.String() != " red" {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "替换文件中的所有匹配项")
	waitSearch(t, tt, "1 个文件中有 1 个结果")
	if a.searchOptions.confirm.Peek() != nil || d.edit.Buffer.String() != " " || len(a.tabs.Peek()) != 1 || !tt.HasExactText("b.txt") {
		t.Fatal(tt.Texts())
	}
	checkBytes(t, d, "red red")
}
