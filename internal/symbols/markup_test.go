package symbols

import (
	"slices"
	"strings"
	"testing"
)

func TestMarkupSymbols(t *testing.T) {
	for _, tc := range []struct {
		language, text string
		want           []Symbol
	}{
		{"Markdown", "## 目录 ##\n\n  章节\n---\n~~~md\n# 引用\n~~~\n<!--\n# 注释\n-->\n    # 代码\n### C#", []Symbol{
			{Name: "目录", Kind: "heading", Line: 0, Column: 3},
			{Name: "章节", Kind: "heading", Line: 2, Column: 2},
			{Name: "C#", Kind: "heading", Line: 11, Column: 4},
		}},
		{"JSON", `{"中文":1,"b":{"c":2}} // "skip":42` + "\n/*\n\"skip\":true\n*/", []Symbol{
			{Name: "中文", Kind: "property", Line: 0, Column: 2},
			{Name: "b", Kind: "property", Line: 0, Column: 13},
			{Name: "c", Kind: "property", Line: 0, Column: 18},
		}},
		{"TOML", "[[server.host]]\n  port = 8080\n# a = 3\nnotes = \"\"\"\nfoo = 1\n\"\"\"\n  \"地址\" = \"localhost\"\n; port = 443", []Symbol{
			{Name: "server.host", Kind: "namespace", Line: 0, Column: 2},
			{Name: "port", Kind: "property", Container: "server.host", Line: 1, Column: 2},
			{Name: "notes", Kind: "property", Container: "server.host", Line: 3, Column: 0},
			{Name: "地址", Kind: "property", Container: "server.host", Line: 6, Column: 3},
		}},
		{"YAML", "server:\n  - '键:名': https://host\n  note: |\n    example: skip\n# skip: 1\n  display name: 中文\n  - https://example.org", []Symbol{
			{Name: "server", Kind: "property", Line: 0, Column: 0},
			{Name: "键:名", Kind: "property", Line: 1, Column: 5},
			{Name: "note", Kind: "property", Line: 2, Column: 2},
			{Name: "display name", Kind: "property", Line: 5, Column: 2},
		}},
	} {
		t.Run(tc.language, func(t *testing.T) {
			scan := markupScanner(tc.language)
			var got []Symbol
			for i, line := range strings.Split(tc.text, "\n") {
				scan(i, line, func(s Symbol) { got = append(got, s) })
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
