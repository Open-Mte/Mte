package languages

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

const maxUserLanguageFileBytes = 256 << 10 // 256 KiB

// UserLanguageConfig describes a Tier-1 user override or custom language
// definition loaded from <configDir>/languages.json or <configDir>/languages/*.json.
type UserLanguageConfig struct {
	Name           string               `json:"name"`
	Disabled       bool                 `json:"disabled,omitempty"`
	Extends        string               `json:"extends,omitempty"`
	Aliases        []string             `json:"aliases,omitempty"`
	Extensions     []string             `json:"extensions,omitempty"`
	Filenames      []string             `json:"filenames,omitempty"`
	Prefixes       []string             `json:"prefixes,omitempty"`
	Interpreters   []string             `json:"interpreters,omitempty"`
	LineComment    string               `json:"lineComment,omitempty"`
	BlockComment   []string             `json:"blockComment,omitempty"`
	Brackets       []UserBracketPair    `json:"brackets,omitempty"`
	AutoClose      []UserBracketPair    `json:"autoClose,omitempty"`
	IncreaseIndent string               `json:"increaseIndent,omitempty"`
	DecreaseIndent string               `json:"decreaseIndent,omitempty"`
	IndentScopes   *bool                `json:"indentScopes,omitempty"`
	WordChars      string               `json:"wordChars,omitempty"`
	TabSize        int                  `json:"tabSize,omitempty"`
	HardTabs       *bool                `json:"hardTabs,omitempty"`
	TreeSitter     string               `json:"treeSitter,omitempty"`
	HighlightQuery string               `json:"highlightQuery,omitempty"`
	Rules          *UserLexerRules      `json:"rules,omitempty"`
}

// UserBracketPair configures bracket matching or auto-closing in user JSON.
type UserBracketPair struct {
	Open  string   `json:"open"`
	Close string   `json:"close"`
	NotIn []string `json:"notIn,omitempty"`
}

// UserLexerRules is the JSON representation of editor.LexerRules.
type UserLexerRules struct {
	LineComments  []string           `json:"lineComments,omitempty"`
	BlockComments [][]string         `json:"blockComments,omitempty"`
	NestComments  bool               `json:"nestComments,omitempty"`
	Strings       []UserStringRule   `json:"strings,omitempty"`
	Words         map[string]string  `json:"words,omitempty"`
	FoldCase      bool               `json:"foldCase,omitempty"`
	IdentChars    string             `json:"identChars,omitempty"`
	CapitalTypes  bool               `json:"capitalTypes,omitempty"`
	Calls         bool               `json:"calls,omitempty"`
	Keys          bool               `json:"keys,omitempty"`
	AssignKeys    bool               `json:"assignKeys,omitempty"`
	Decorator     string             `json:"decorator,omitempty"`
	Directives    bool               `json:"directives,omitempty"`
	Regexps       bool               `json:"regexps,omitempty"`
	Variables     bool               `json:"variables,omitempty"`
	Lifetimes     bool               `json:"lifetimes,omitempty"`
	Operators     string             `json:"operators,omitempty"`
}

// UserStringRule is the JSON representation of editor.StringRule.
type UserStringRule struct {
	Open               string `json:"open"`
	Close              string `json:"close,omitempty"`
	Prefix             string `json:"prefix,omitempty"`
	Escape             string `json:"escape,omitempty"`
	Multiline          bool   `json:"multiline,omitempty"`
	InterpolationOpen  string `json:"interpolationOpen,omitempty"`
	InterpolationClose string `json:"interpolationClose,omitempty"`
	Variables          bool   `json:"variables,omitempty"`
	Kind               string `json:"kind,omitempty"`
}

type userLanguagesEnvelope struct {
	Languages []UserLanguageConfig `json:"languages"`
}

func loadUserConfigs(dir string) ([]UserLanguageConfig, []error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	var (
		configs []UserLanguageConfig
		errs    []error
	)
	if cfgs, err := readUserLanguageFile(filepath.Join(dir, "languages.json")); err != nil {
		if !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	} else {
		configs = append(configs, cfgs...)
	}

	subDir := filepath.Join(dir, "languages")
	entries, err := os.ReadDir(subDir)
	if err != nil {
		if !os.IsNotExist(err) {
			errs = append(errs, fmt.Errorf("languages: %w", err))
		}
		return configs, errs
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		files = append(files, filepath.Join(subDir, e.Name()))
	}
	slices.Sort(files)
	for _, path := range files {
		cfgs, err := readUserLanguageFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		configs = append(configs, cfgs...)
	}
	return configs, errs
}

func readUserLanguageFile(path string) ([]UserLanguageConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUserLanguageFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if len(data) > maxUserLanguageFileBytes {
		return nil, fmt.Errorf("%s: exceeds %d byte limit", filepath.Base(path), maxUserLanguageFileBytes)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []UserLanguageConfig
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		return list, nil
	}
	var env userLanguagesEnvelope
	if err := json.Unmarshal(data, &env); err == nil && env.Languages != nil {
		return env.Languages, nil
	}
	var single UserLanguageConfig
	if err := json.Unmarshal(data, &single); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if strings.TrimSpace(single.Name) == "" {
		return nil, fmt.Errorf("%s: language definition requires a name", filepath.Base(path))
	}
	return []UserLanguageConfig{single}, nil
}

func compileUserLexerRules(r *UserLexerRules) (editor.Tokenizer, error) {
	if r == nil {
		return nil, errors.New("nil lexer rules")
	}
	rules := editor.LexerRules{
		LineComments: slices.Clone(r.LineComments),
		NestComments: r.NestComments,
		FoldCase:     r.FoldCase,
		IdentChars:   r.IdentChars,
		CapitalTypes: r.CapitalTypes,
		Calls:        r.Calls,
		Keys:         r.Keys,
		AssignKeys:   r.AssignKeys,
		Directives:   r.Directives,
		Regexps:      r.Regexps,
		Variables:    r.Variables,
		Lifetimes:    r.Lifetimes,
		Operators:    r.Operators,
	}
	if r.Decorator != "" {
		if len(r.Decorator) != 1 {
			return nil, fmt.Errorf("decorator %q must be a single ASCII character", r.Decorator)
		}
		rules.Decorator = r.Decorator[0]
	}
	for _, bc := range r.BlockComments {
		if len(bc) != 2 {
			return nil, fmt.Errorf("block comment %v must have open and close delimiters", bc)
		}
		rules.BlockComments = append(rules.BlockComments, [2]string{bc[0], bc[1]})
	}
	for _, sr := range r.Strings {
		var esc byte
		if sr.Escape != "" {
			if len(sr.Escape) != 1 {
				return nil, fmt.Errorf("string escape %q must be a single ASCII character", sr.Escape)
			}
			esc = sr.Escape[0]
		}
		kind := editor.TokenString
		if sr.Kind != "" {
			k, ok := parseTokenKindName(sr.Kind)
			if !ok {
				return nil, fmt.Errorf("unknown token kind %q", sr.Kind)
			}
			kind = k
		}
		rules.Strings = append(rules.Strings, editor.StringRule{
			Open:               sr.Open,
			Close:              sr.Close,
			Prefix:             sr.Prefix,
			Escape:             esc,
			Multiline:          sr.Multiline,
			InterpolationOpen:  sr.InterpolationOpen,
			InterpolationClose: sr.InterpolationClose,
			Variables:          sr.Variables,
			Kind:               kind,
		})
	}
	if len(r.Words) > 0 {
		rules.Words = make(map[string]editor.TokenKind, len(r.Words))
		for w, ks := range r.Words {
			k, ok := parseTokenKindName(ks)
			if !ok {
				return nil, fmt.Errorf("unknown token kind %q for word %q", ks, w)
			}
			rules.Words[w] = k
		}
	}
	return editor.NewLexer(rules)
}

func compileUserBrackets(pairs []UserBracketPair) ([]editor.BracketPair, error) {
	out := make([]editor.BracketPair, 0, len(pairs))
	for _, p := range pairs {
		if p.Open == "" || p.Close == "" {
			return nil, fmt.Errorf("bracket pair %q/%q requires both open and close", p.Open, p.Close)
		}
		bp := editor.BracketPair{Open: p.Open, Close: p.Close}
		for _, ks := range p.NotIn {
			k, ok := parseTokenKindName(ks)
			if !ok {
				return nil, fmt.Errorf("unknown bracket notIn token kind %q", ks)
			}
			bp.NotIn = append(bp.NotIn, k)
		}
		out = append(out, bp)
	}
	return out, nil
}

func compileOptionalRegexp(pattern string) (*regexp.Regexp, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, nil
	}
	return regexp.Compile(pattern)
}

func parseTokenKindName(name string) (editor.TokenKind, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "text", "plain":
		return editor.TokenText, true
	case "keyword":
		return editor.TokenKeyword, true
	case "type":
		return editor.TokenType, true
	case "function":
		return editor.TokenFunction, true
	case "variable":
		return editor.TokenVariable, true
	case "property":
		return editor.TokenProperty, true
	case "constant":
		return editor.TokenConstant, true
	case "number":
		return editor.TokenNumber, true
	case "string":
		return editor.TokenString, true
	case "escape":
		return editor.TokenEscape, true
	case "regexp", "regex":
		return editor.TokenRegexp, true
	case "comment":
		return editor.TokenComment, true
	case "operator":
		return editor.TokenOperator, true
	case "punctuation":
		return editor.TokenPunctuation, true
	case "tag":
		return editor.TokenTag, true
	case "attribute":
		return editor.TokenAttribute, true
	case "meta":
		return editor.TokenMeta, true
	case "heading":
		return editor.TokenHeading, true
	case "emphasis":
		return editor.TokenEmphasis, true
	case "strong":
		return editor.TokenStrong, true
	case "link":
		return editor.TokenLink, true
	case "code":
		return editor.TokenCode, true
	case "inserted":
		return editor.TokenInserted, true
	case "deleted":
		return editor.TokenDeleted, true
	case "invalid":
		return editor.TokenInvalid, true
	default:
		return editor.TokenText, false
	}
}
