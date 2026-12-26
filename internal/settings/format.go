package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	FormatOnSave        = "format.onSave"
	FormatFixOnSave     = "format.fixOnSave"
	FormatOnSaveExclude = "format.onSaveExclude"
	FormatCommands      = "format.commands"
)

// FormatConfig is the in-memory view combining format.onSave, format.fixOnSave,
// format.onSaveExclude, and format.commands for a settings layer or merged view.
type FormatConfig struct {
	OnSave        *bool             `json:"onSave,omitempty"`
	FixOnSave     *bool             `json:"fixOnSave,omitempty"`
	OnSaveExclude []string          `json:"onSaveExclude,omitempty"`
	Commands      map[string]string `json:"commands,omitempty"`
}

func (c FormatConfig) IsEmpty() bool {
	return c.OnSave == nil && c.FixOnSave == nil && len(c.OnSaveExclude) == 0 && len(c.Commands) == 0
}

func (c FormatConfig) Clone() FormatConfig {
	out := FormatConfig{
		OnSaveExclude: slices.Clone(c.OnSaveExclude),
	}
	if c.OnSave != nil {
		v := *c.OnSave
		out.OnSave = &v
	}
	if c.FixOnSave != nil {
		v := *c.FixOnSave
		out.FixOnSave = &v
	}
	if len(c.Commands) > 0 {
		out.Commands = make(map[string]string, len(c.Commands))
		for k, v := range c.Commands {
			out.Commands[k] = v
		}
	}
	return out
}

// MergeFormatConfigs merges overlay on top of base at field and per-language
// granularity so workspace settings refine user settings without wiping them.
func MergeFormatConfigs(base, overlay FormatConfig) FormatConfig {
	out := base.Clone()
	if overlay.OnSave != nil {
		v := *overlay.OnSave
		out.OnSave = &v
	}
	if overlay.FixOnSave != nil {
		v := *overlay.FixOnSave
		out.FixOnSave = &v
	}
	if len(overlay.OnSaveExclude) > 0 {
		out.OnSaveExclude = slices.Clone(overlay.OnSaveExclude)
	}
	if len(overlay.Commands) > 0 {
		if out.Commands == nil {
			out.Commands = make(map[string]string, len(overlay.Commands))
		}
		for k, v := range overlay.Commands {
			out.Commands[k] = v
		}
	}
	return out
}

// ParseFormatOnSaveExclude parses the JSON string array stored under
// format.onSaveExclude.
func ParseFormatOnSaveExclude(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var raw []string
	if err := json.Unmarshal([]byte(value), &raw); err != nil || raw == nil {
		return nil, errors.New("format.onSaveExclude must be a JSON string array")
	}
	var out []string
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		lang := strings.ToLower(strings.TrimSpace(item))
		if lang == "" || seen[lang] {
			continue
		}
		seen[lang] = true
		out = append(out, lang)
	}
	return out, nil
}

// FormatFormatOnSaveExclude returns canonical JSON for format.onSaveExclude, or "" when empty.
func FormatFormatOnSaveExclude(excludes []string) string {
	if len(excludes) == 0 {
		return ""
	}
	b, err := json.Marshal(excludes)
	if err != nil {
		return ""
	}
	return string(b)
}

// ParseFormatCommands parses the JSON object stored under format.commands.
// Each language value may be a command string or a string array.
func ParseFormatCommands(value string) (map[string]string, error) {
	if strings.TrimSpace(value) == "" {
		return map[string]string{}, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value), &raw); err != nil || raw == nil {
		return nil, errors.New("format.commands must be a JSON object")
	}
	cmds := make(map[string]string, len(raw))
	for lang, data := range raw {
		key := strings.ToLower(strings.TrimSpace(lang))
		if key == "" {
			return nil, errors.New("format.commands language key must not be empty")
		}
		var str string
		if err := json.Unmarshal(data, &str); err == nil {
			str = strings.TrimSpace(str)
			if str != "" {
				cmds[key] = str
			}
			continue
		}
		var arr []string
		if err := json.Unmarshal(data, &arr); err == nil {
			cleaned := make([]string, 0, len(arr))
			for _, arg := range arr {
				if strings.TrimSpace(arg) != "" {
					cleaned = append(cleaned, arg)
				}
			}
			if len(cleaned) > 0 {
				cmds[key] = JoinCommandArgs(cleaned)
			}
			continue
		}
		return nil, errors.New("format.commands values must be strings or string arrays")
	}
	return cmds, nil
}

// FormatFormatCommands returns canonical JSON for format.commands, or "" when empty.
func FormatFormatCommands(commands map[string]string) string {
	if len(commands) == 0 {
		return ""
	}
	b, err := json.Marshal(commands)
	if err != nil {
		return ""
	}
	return string(b)
}

// SplitCommandArgs splits a command template string into argv tokens,
// supporting single quotes, double quotes, and backslash escapes.
func SplitCommandArgs(line string) ([]string, error) {
	var (
		args    []string
		buf     strings.Builder
		inToken bool
		quote   byte
	)
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			if quote == '"' && ch == '\\' && i+1 < len(line) {
				next := line[i+1]
				if next == '"' || next == '\\' {
					buf.WriteByte(next)
					i++
					continue
				}
			}
			buf.WriteByte(ch)
			continue
		}
		switch ch {
		case ' ', '\t', '\r', '\n':
			if inToken {
				args = append(args, buf.String())
				buf.Reset()
				inToken = false
			}
		case '\'', '"':
			quote = ch
			inToken = true
		case '\\':
			if i+1 < len(line) && (line[i+1] == ' ' || line[i+1] == '\t' || line[i+1] == '"' || line[i+1] == '\'' || line[i+1] == '\\') {
				buf.WriteByte(line[i+1])
				i++
				inToken = true
				continue
			}
			buf.WriteByte(ch)
			inToken = true
		default:
			buf.WriteByte(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote in command")
	}
	if inToken {
		args = append(args, buf.String())
	}
	return args, nil
}

// JoinCommandArgs formats argv tokens back into a command string, quoting any
// token that contains whitespace or quotes.
func JoinCommandArgs(args []string) string {
	parts := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "" {
			continue
		}
		if strings.ContainsAny(arg, " \t\"'") {
			escaped := strings.ReplaceAll(arg, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			parts = append(parts, `"`+escaped+`"`)
		} else {
			parts = append(parts, arg)
		}
	}
	return strings.Join(parts, " ")
}

// FormatPolicy records per-project formatter tool approvals outside project
// directories so project-local or workspace-configured formatters require
// explicit user consent once per exact (root, executable, args) tuple.
type FormatPolicy struct {
	Approved []string `json:"approved,omitempty"`
}

func (p FormatPolicy) Clone() FormatPolicy {
	return FormatPolicy{Approved: slices.Clone(p.Approved)}
}

func (p FormatPolicy) IsApproved(record string) bool {
	return record != "" && slices.Contains(p.Approved, record)
}

func (p *FormatPolicy) Approve(record string) bool {
	if record == "" || slices.Contains(p.Approved, record) {
		return false
	}
	p.Approved = append(p.Approved, record)
	return true
}

func (s Store) LoadFormatPolicy() (FormatPolicy, error) {
	if s.Dir == "" {
		return FormatPolicy{}, nil
	}
	data, err := readData(filepath.Join(s.Dir, "format-policy.json"))
	if os.IsNotExist(err) {
		return FormatPolicy{}, nil
	}
	if err != nil {
		return FormatPolicy{}, err
	}
	var policy FormatPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return FormatPolicy{}, err
	}
	return policy, nil
}

func (s Store) SaveFormatPolicy(policy FormatPolicy) error {
	if s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(filepath.Join(s.Dir, "format-policy.json"), policy)
}
