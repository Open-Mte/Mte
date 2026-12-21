package languages

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// captureToTokenKind maps a Tree-sitter highlight capture name (following
// tree-sitter / nvim-treesitter dot-delimited conventions) to a MyGo TokenKind.
func captureToTokenKind(capture string) editor.TokenKind {
	name := strings.TrimPrefix(strings.TrimSpace(capture), "@")
	if name == "" {
		return editor.TokenText
	}
	for {
		if k, ok := exactCaptureKinds[name]; ok {
			return k
		}
		i := strings.LastIndexByte(name, '.')
		if i <= 0 {
			return editor.TokenText
		}
		name = name[:i]
	}
}

var exactCaptureKinds = map[string]editor.TokenKind{
	// Keywords & control flow
	"keyword":              editor.TokenKeyword,
	"keyword.directive":    editor.TokenMeta,
	"keyword.import":       editor.TokenKeyword,
	"keyword.operator":     editor.TokenOperator,
	"conditional":          editor.TokenKeyword,
	"repeat":               editor.TokenKeyword,
	"exception":            editor.TokenKeyword,
	"include":              editor.TokenKeyword,
	"storageclass":         editor.TokenKeyword,
	"preproc":              editor.TokenMeta,
	"define":               editor.TokenMeta,
	"annotation":           editor.TokenMeta,
	"decorator":            editor.TokenMeta,
	"attribute":            editor.TokenAttribute,
	"attribute.builtin":    editor.TokenMeta,
	"label":                editor.TokenMeta,
	"pragma":               editor.TokenMeta,

	// Types & modules
	"type":                 editor.TokenType,
	"type.builtin":         editor.TokenType,
	"type.definition":      editor.TokenType,
	"type.qualifier":       editor.TokenKeyword,
	"constructor":          editor.TokenType,
	"namespace":            editor.TokenType,
	"module":               editor.TokenType,
	"module.builtin":       editor.TokenType,
	"class":                editor.TokenType,
	"interface":            editor.TokenType,
	"struct":               editor.TokenType,
	"enum":                 editor.TokenType,
	"definition.type":      editor.TokenType,

	// Functions & methods
	"function":             editor.TokenFunction,
	"function.builtin":     editor.TokenFunction,
	"function.call":        editor.TokenFunction,
	"function.method":      editor.TokenFunction,
	"function.macro":       editor.TokenMeta,
	"method":               editor.TokenFunction,
	"definition.function":  editor.TokenFunction,
	"reference.call":       editor.TokenFunction,

	// Variables, parameters & properties
	"variable":             editor.TokenVariable,
	"variable.builtin":     editor.TokenKeyword,
	"variable.parameter":   editor.TokenVariable,
	"variable.member":      editor.TokenProperty,
	"parameter":            editor.TokenVariable,
	"property":             editor.TokenProperty,
	"field":                editor.TokenProperty,

	// Constants & literals
	"constant":             editor.TokenConstant,
	"constant.builtin":     editor.TokenConstant,
	"constant.macro":       editor.TokenMeta,
	"boolean":              editor.TokenConstant,
	"number":               editor.TokenNumber,
	"number.float":         editor.TokenNumber,
	"float":                editor.TokenNumber,

	// Strings, escapes & regexps
	"string":               editor.TokenString,
	"string.escape":        editor.TokenEscape,
	"string.regexp":        editor.TokenRegexp,
	"string.regex":         editor.TokenRegexp,
	"string.special":       editor.TokenEscape,
	"string.special.url":   editor.TokenLink,
	"string.special.path":  editor.TokenString,
	"string.special.symbol": editor.TokenConstant,
	"character":            editor.TokenString,
	"character.special":    editor.TokenEscape,
	"escape":               editor.TokenEscape,
	"regexp":               editor.TokenRegexp,
	"regex":                editor.TokenRegexp,

	// Comments
	"comment":              editor.TokenComment,
	"comment.documentation": editor.TokenComment,
	"comment.error":        editor.TokenInvalid,
	"comment.warning":      editor.TokenMeta,
	"comment.todo":         editor.TokenMeta,
	"comment.note":         editor.TokenMeta,

	// Operators & punctuation
	"operator":             editor.TokenOperator,
	"punctuation":          editor.TokenPunctuation,
	"punctuation.bracket":  editor.TokenPunctuation,
	"punctuation.delimiter": editor.TokenPunctuation,
	"punctuation.special":  editor.TokenEscape,

	// Tags (HTML/XML/JSX/Vue/Svelte)
	"tag":                  editor.TokenTag,
	"tag.builtin":          editor.TokenTag,
	"tag.attribute":        editor.TokenAttribute,
	"tag.delimiter":        editor.TokenPunctuation,

	// Markup (Markdown / Typst / LaTeX / AsciiDoc / Org)
	"markup.heading":       editor.TokenHeading,
	"markup.italic":        editor.TokenEmphasis,
	"markup.strong":        editor.TokenStrong,
	"markup.bold":          editor.TokenStrong,
	"markup.link":          editor.TokenLink,
	"markup.link.url":      editor.TokenLink,
	"markup.link.label":    editor.TokenLink,
	"markup.raw":           editor.TokenCode,
	"markup.raw.block":     editor.TokenCode,
	"markup.raw.inline":    editor.TokenCode,
	"markup.list":          editor.TokenPunctuation,
	"markup.quote":         editor.TokenComment,
	"markup.math":          editor.TokenNumber,
	"text.title":           editor.TokenHeading,
	"text.emphasis":        editor.TokenEmphasis,
	"text.strong":          editor.TokenStrong,
	"text.uri":             editor.TokenLink,
	"text.reference":       editor.TokenLink,
	"text.literal":         editor.TokenCode,
	"text.diff.add":        editor.TokenInserted,
	"text.diff.delete":     editor.TokenDeleted,

	// Diff & errors
	"diff.plus":            editor.TokenInserted,
	"diff.minus":           editor.TokenDeleted,
	"diff.delta":           editor.TokenMeta,
	"error":                editor.TokenInvalid,
	"invalid":              editor.TokenInvalid,
	"embedded":             editor.TokenText,
}
