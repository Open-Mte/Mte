package workspace

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
	"mte/internal/symbols"
)

// SymbolBuffer captures an open editor's text and language override together.
// A nil language is plain text, even when the path has a known extension.
type SymbolBuffer struct {
	Snapshot editor.Snapshot
	Language *editor.Language
}

// SymbolMatch uses a workspace-relative path and zero-based line and byte
// column. DisplayColumn is the one-based character column shown in Quick Open.
type SymbolMatch struct {
	Path string
	symbols.Symbol
	DisplayColumn int
}

// WalkSymbols visits each nonempty file's declarations in workspace order.
// The caller can keep the batches and filter them without rereading files.
func WalkSymbols(ctx context.Context, root string, rules *Exclusions, buffers map[string]SymbolBuffer, visit func([]SymbolMatch)) error {
	return WalkNamedSymbols(ctx, root, rules, buffers, "", visit)
}

// WalkNamedSymbols restricts the walk to an exact, case-sensitive name when
// supplied. Filter before copying labels or retaining the per-file batch.
func WalkNamedSymbols(ctx context.Context, root string, rules *Exclusions, buffers map[string]SymbolBuffer, exact string, visit func([]SymbolMatch)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	var buf []byte
	return walkFiles(ctx, r, rules, func(path string) error {
		name := filepath.FromSlash(path)
		doc, open := buffers[name]
		if open {
			if doc.Language == nil || doc.Snapshot.Len() > maxBytes {
				return nil
			}
			valid := true
			doc.Snapshot.Chunks(0, doc.Snapshot.Len(), func(s string) bool {
				valid = strings.IndexByte(s, 0) < 0 && utf8.ValidString(s)
				return valid
			})
			if !valid {
				return nil
			}
		} else {
			var ok bool
			buf, ok = readText(r, name, buf)
			if !ok {
				return nil
			}
			// Most files don't mention the requested name. Avoid building a
			// buffer and parsing them, but allow escaped configuration keys.
			if exact != "" && !bytes.Contains(buf, []byte(exact)) && bytes.IndexByte(buf, '\\') < 0 {
				return nil
			}
			// Match the editor's BOM removal and normalization of CR/LF.
			text := string(bytes.TrimPrefix(buf, []byte("\xef\xbb\xbf")))
			doc.Language = languages.Default().ForText(name, text)
			if doc.Language == nil {
				return nil
			}
			doc.Snapshot = editor.NewBuffer(text).Snapshot()
		}
		// Tokens can be substrings of long source lines. Keep only their
		// text and share each kind and container across its members.
		labels := make(map[string]string)
		keep := func(text string) string {
			if s := labels[text]; s != "" || text == "" {
				return s
			}
			s := strings.Clone(text)
			labels[s] = s
			return s
		}
		var matches []SymbolMatch
		symbols.ScanPositions(ctx, doc.Language, doc.Snapshot, func(s symbols.Symbol, column int) {
			if exact != "" && s.Name != exact {
				return
			}
			s.Name = strings.Clone(s.Name)
			s.Kind = keep(s.Kind)
			s.Container = keep(s.Container)
			matches = append(matches, SymbolMatch{name, s, column})
		})
		if len(matches) != 0 && ctx.Err() == nil {
			visit(matches)
		}
		return ctx.Err()
	})
}
