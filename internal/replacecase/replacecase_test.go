package replacecase

import (
	"strings"
	"testing"
)

func TestApply(t *testing.T) {
	for _, tc := range []struct{ matched, replacement, want string }{
		{"", "Mixed", "Mixed"},
		{"FOO", "", ""},
		{"FOO", "barBaz", "BARBAZ"},
		{"foo", "barBaz", "barbaz"},
		{"Foo", "barBaz", "BarBaz"},
		{"fOo", "HTTPServer", "hTTPServer"},
		{"FOo", "iOS", "IOS"},
		{"1Foo", "iOS", "iOS"},
		{"A1.2", "beta", "BETA"},
		{"123", "beta", "BETA"},
		{"中文", "barBaz", "BARBAZ"},
		{"中Foo", "barBaz", "barBaz"},
		{"école", "ÉTÉ", "été"},
		{"ÄÖÜ", "straße", "STRASSE"},
		{"ß", "HELLO", "hello"},
		{"abc", "İSTANBUL", "i\u0307stanbul"},
		{"abc", "ΚΟΣΜΟΣ", "κοσμος"},
		{"École", "ßetaForm", "SSetaForm"},
		{"éCole", "ÄBC", "äBC"},
		{"𐐀abc", "𐐨Mixed", "𐐀Mixed"},
	} {
		if got := Apply(tc.matched, tc.replacement); got != tc.want {
			t.Errorf("Apply(%q, %q) = %q, want %q", tc.matched, tc.replacement, got, tc.want)
		}
	}
}

func TestApplySegments(t *testing.T) {
	for _, tc := range []struct{ matched, replacement, want string }{
		{"foo-BAR", "HELLO-world", "hello-WORLD"},
		{"FOO_bar_Baz", "one_Two_threeFour", "ONE_two_ThreeFour"},
		{"foo-BAR", "HELLO--world", "hELLO--world"},
		{"foo-BAR_baz", "HELLO-world_Some", "hELLO-world_Some"},
		{"FOO_bar-baz_qux", "abc_xyz-MixedWord", "ABC_xyz-mixedword"},
		{"-foo--BAR-", "One-ABC-Two-xyz-End", "One-abc-Two-XYZ-End"},
		{"ABC_Def_", "a__foo", "A__foo"},
		{"中文_äÄ", "abc_ÉCOLE", "ABC_éCOLE"},
	} {
		if got := Apply(tc.matched, tc.replacement); got != tc.want {
			t.Errorf("Apply(%q, %q) = %q, want %q", tc.matched, tc.replacement, got, tc.want)
		}
	}
}

func TestApplyLongIdentifier(t *testing.T) {
	const count = 10000
	got := Apply(strings.Repeat("a_B_", count), strings.Repeat("X_y_", count))
	if got != strings.Repeat("x_Y_", count) {
		t.Fatal("lost segments in long identifier")
	}
}

func TestLiteral(t *testing.T) {
	for _, tc := range []struct {
		value  string
		regex  bool
		want   string
		static bool
	}{
		{"$1$$", false, "$1$$", true},
		{"$1", true, "", false},
		{"bar-${name}", true, "", false},
		{"$$$name", true, "", false},
		{"$$foo$", true, "$foo$", true},
		{"a$ b", true, "a$ b", true},
	} {
		if got, static := Literal(tc.value, tc.regex); got != tc.want || static != tc.static {
			t.Errorf("Literal(%q, %v) = %q, %v", tc.value, tc.regex, got, static)
		}
	}
}
