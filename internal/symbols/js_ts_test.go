package symbols

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestScriptScanner(t *testing.T) {
	lines := []string{
		"export const enum State { idle, busy }",
		"export type Pair = [string, string]",
		"interface Source { load(key: string): Promise<Pair>; }",
		"export abstract class 数据源<T>",
		"{",
		"  private readonly id: number;",
		"  public async load(key: string) {",
		"    if (key) { notify(key); }",
		"    load(key);",
		"  }",
		"  retry = async () => this.load();",
		"}",
		"export default async function* fetchAll() {}",
		"const parse = <T>(s: string): T => JSON.parse(s)",
		"let active = items.map(x => x.enabled);",
		"export const MAX = 100; const $next = x => x+1;",
		"class 甲 { #加载() {} }",
	}
	src := editor.NewBuffer(strings.Join(lines, "\n")).Snapshot()
	got := Scan(t.Context(), editor.LanguageNamed("TypeScript"), src)
	var want []Symbol
	expect := func(line int, name, kind, owner string) {
		want = append(want, Symbol{Name: name, Kind: kind, Container: owner, Line: line, Column: strings.Index(lines[line], name)})
	}
	expect(0, "State", "enum", "")
	expect(1, "Pair", "type", "")
	expect(2, "Source", "interface", "")
	expect(2, "load", "method", "Source")
	expect(3, "数据源", "class", "")
	expect(5, "id", "property", "数据源")
	expect(6, "load", "method", "数据源")
	expect(10, "retry", "method", "数据源")
	expect(12, "fetchAll", "function", "")
	expect(13, "parse", "function", "")
	expect(14, "active", "variable", "")
	expect(15, "MAX", "constant", "")
	expect(15, "$next", "function", "")
	expect(16, "甲", "class", "")
	expect(16, "#加载", "method", "甲")
	if !slices.Equal(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestScriptIgnoresLiteralsAndCalls(t *testing.T) {
	text := "/* class Hidden {\n  save() {}\n} */\n" +
		"console.log('function fake() {}');\n" +
		"const pattern = /class Fake {}/;\n" +
		"/* 注释 */ class Client { async save() { send(); } }\n" +
		"class Server { save() {} }\n" +
		"if (active) { save(); }"
	src := editor.NewBuffer(text).Snapshot()
	got := Scan(t.Context(), editor.LanguageNamed("JavaScript"), src)
	want := []Symbol{
		{"pattern", "constant", "", 4, len("const ")},
		{"Client", "class", "", 5, len("/* 注释 */ class ")},
		{"save", "method", "Client", 5, len("/* 注释 */ class Client { async ")},
		{"Server", "class", "", 6, len("class ")},
		{"save", "method", "Server", 6, len("class Server { ")},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestScriptObjectHierarchy(t *testing.T) {
	lines := []string{
		"const privateOptions = { cache: 'no-store' as const }",
		"export const h5Api = {",
		"  async getWechatConfig() {",
		"    const result = {",
		"      appid: 'a',",
		"      agentid: 'b',",
		"    }",
		"    return result",
		"  },",
		"  exchangeWechatCode() {},",
		"}",
	}
	src := editor.NewBuffer(strings.Join(lines, "\n")).Snapshot()
	got := Scan(t.Context(), editor.LanguageNamed("TypeScript"), src)
	var want []Symbol
	expect := func(line int, name, kind, owner string) {
		want = append(want, Symbol{Name: name, Kind: kind, Container: owner, Line: line, Column: strings.Index(lines[line], name)})
	}
	expect(0, "privateOptions", "constant", "")
	expect(0, "cache", "property", "privateOptions")
	expect(1, "h5Api", "constant", "")
	expect(2, "getWechatConfig", "method", "h5Api")
	expect(3, "result", "constant", "getWechatConfig")
	expect(4, "appid", "property", "result")
	expect(5, "agentid", "property", "result")
	expect(9, "exchangeWechatCode", "method", "h5Api")
	if !slices.Equal(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
