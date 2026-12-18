package symbols

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestGoSymbols(t *testing.T) {
	text := `package demo
//line other.go:400
type Pair[K, V any] struct {
	左, Right V
	*other.Base
}
type Reader interface { Read() }
type Alias = Reader
const ( A, _ = 1, 2 )
var X, Y = "func Fake()", 3
func (p *Pair[K,V]) Read() { var local int }
// func Ignored() {}
func Main() {
`
	var got []Symbol
	scanGo(t.Context(), editor.NewBuffer(text).Snapshot(), func(s Symbol) { got = append(got, s) })
	want := []Symbol{
		{"Pair", "struct", "", 2, 5},
		{"左", "field", "Pair", 3, 1},
		{"Right", "field", "Pair", 3, len("\t左, ")},
		{"Base", "field", "Pair", 4, 8},
		{"Reader", "interface", "", 6, 5},
		{"Read", "method", "Reader", 6, 24},
		{"Alias", "type", "", 7, 5},
		{"A", "constant", "", 8, 8},
		{"X", "variable", "", 9, 4},
		{"Y", "variable", "", 9, 7},
		{"Read", "method", "Pair", 10, 20},
		{"Main", "function", "", 12, 5},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestGoFragmentAndCancellation(t *testing.T) {
	src := editor.NewBuffer("func Hello() {}\nfunc World() {}").Snapshot()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var got []Symbol
	scanGo(ctx, src, func(s Symbol) {
		got = append(got, s)
		cancel()
	})
	if !slices.Equal(got, []Symbol{{"Hello", "function", "", 0, 5}}) {
		t.Fatal(got)
	}
}
