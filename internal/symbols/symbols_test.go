package symbols

import (
	"github.com/egoist/mygo/ui/editor"
	"slices"
	"testing"
)

func TestPythonSymbols(t *testing.T) {
	src := editor.NewBuffer("MAX = 3\n# def hidden():\nclass 客户端:\n    '''\n    def falseHit(): pass\n    '''\n    async def 连接(self): pass\n\ndef helper(): pass\n")
	got := Scan(t.Context(), editor.LanguageNamed("Python"), src.Snapshot())
	want := []Symbol{{"MAX", "constant", "", 0, 0}, {"客户端", "class", "", 2, 6}, {"连接", "method", "客户端", 6, 14}, {"helper", "function", "", 8, 4}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
}
func TestDeclarationSymbols(t *testing.T) {
	for _, tc := range []struct{ lang, body, want string }{
		{"Java", "public static void main(String[] args) {", "main"},
		{"C++", "int main(int argc, char** argv) {", "main"},
		{"Rust", "pub async fn start() {", "start"},
		{"Shell", "setup() {", "setup"},
		{"Swift", "private func start() {", "start"},
		{"SQL", "CREATE TABLE people (id INT);", "people"},
		{"Kotlin", "fun hello() {", "hello"},
	} {
		got := Scan(t.Context(), editor.LanguageNamed(tc.lang), editor.NewBuffer(tc.body).Snapshot())
		if len(got) != 1 || got[0].Name != tc.want {
			t.Errorf("%s: %+v", tc.lang, got)
		}
	}
}
