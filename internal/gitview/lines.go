package gitview

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

const utf8BOM = "\ufeff"

// CanCompareLines limits per-editor comparisons independently of full file diffs.
func CanCompareLines(size, lineCount int) bool {
	return size <= 2<<20 && lineCount <= 50_000
}

func lineText(s string) (string, error) {
	if !CanCompareLines(len(s), 0) {
		return "", errors.New(loc.GitLineDiffTooLarge())
	}
	if strings.IndexByte(s, 0) >= 0 || !utf8.ValidString(s) {
		return "", errors.New(loc.GitBinaryDiff())
	}
	s = strings.TrimPrefix(s, utf8BOM)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if !CanCompareLines(len(s), strings.Count(s, "\n")+1) {
		return "", errors.New(loc.GitLineDiffTooLarge())
	}
	return s, nil
}

// IndexText returns a stage-zero regular file, with its original bytes. An
// untracked, unmerged or non-file entry has no base for partial staging.
func IndexText(ctx context.Context, root, path string) (string, error) {
	if root == "" || !validPath(path) {
		return "", errors.New(loc.GitInvalidPath())
	}
	out, err := command(ctx, root, "--literal-pathspecs", "ls-files", "-z", "--stage", "--", path).Output()
	if err != nil {
		return "", err
	}
	header, name, _ := strings.Cut(string(out), "\t")
	fields := strings.Fields(header)
	if name != path+"\x00" || len(fields) != 3 || fields[2] != "0" ||
		(fields[0] != "100644" && fields[0] != "100755") || !commitID(fields[1]) {
		return "", errors.New(loc.GitFileStatusChanged())
	}
	text, err := blob(ctx, root, fields[1])
	if err != nil {
		return "", err
	}
	if _, err := lineText(text); err != nil {
		return "", err
	}
	return text, nil
}

// LineChanges returns zero-based half-open ranges. DiffPatch uses the
// editor's line algorithm without touching UI signals on a worker goroutine.
// Its context can join nearby edits, so keep each run of +/- lines separate.
func LineChanges(before, after string) []editor.DiffHunk {
	a, err := lineText(before)
	if err != nil {
		return nil
	}
	b, err := lineText(after)
	if err != nil || a == b {
		return nil
	}
	var changes []editor.DiffHunk
	for _, group := range editor.DiffPatch("", "", a, b).Hunks {
		old, cur := max(0, group.OldStart-1), max(0, group.NewStart-1)
		var h *editor.DiffHunk
		for _, line := range group.Lines {
			switch line[0] {
			case ' ':
				old++
				cur++
				h = nil
			case '+', '-':
				if h == nil {
					changes = append(changes, editor.DiffHunk{OldStart: old, NewStart: cur})
					h = &changes[len(changes)-1]
				}
				if line[0] == '-' {
					old++
				} else {
					cur++
				}
				h.OldEnd, h.NewEnd = old, cur
			}
		}
	}
	return changes
}

// SelectedLines clips changes to [start,end) on the working side. A deletion
// belongs to the gap just before its NewStart. For a partial replacement
// pair lines by offset, leaving surplus old lines for the next review.
func SelectedLines(hunks []editor.DiffHunk, start, end int) []editor.DiffHunk {
	var selected []editor.DiffHunk
	for _, h := range hunks {
		if start < end && start <= h.NewStart && h.NewEnd <= end && h.NewStart < end {
			selected = append(selected, h)
			continue
		}
		lo, hi := max(start, h.NewStart), min(end, h.NewEnd)
		if lo < hi {
			selected = append(selected, editor.DiffHunk{
				OldStart: min(h.OldStart+(lo-h.NewStart), h.OldEnd),
				OldEnd:   min(h.OldStart+(hi-h.NewStart), h.OldEnd),
				NewStart: lo, NewEnd: hi,
			})
		}
	}
	return selected
}

// lineStarts maps editor lines back to the original bytes, including mixed
// line endings. The final offset is the end of the last physical line.
func lineStarts(s string) []int {
	starts := []int{0}
	for at := 0; at < len(s); {
		i := strings.IndexAny(s[at:], "\r\n")
		if i < 0 {
			return append(starts, len(s))
		}
		at += i + 1
		if s[at-1] == '\r' && at < len(s) && s[at] == '\n' {
			at++
		}
		starts = append(starts, at)
	}
	return starts
}

func lastEnding(s string) string {
	if strings.HasSuffix(s, "\r\n") {
		return "\r\n"
	}
	if strings.HasSuffix(s, "\n") || strings.HasSuffix(s, "\r") {
		return s[len(s)-1:]
	}
	return ""
}

func stagedText(before, after string, selected []editor.DiffHunk) (string, error) {
	changes := LineChanges(before, after)
	old := strings.TrimPrefix(before, utf8BOM)
	cur := strings.TrimPrefix(after, utf8BOM)
	a, b := lineStarts(old), lineStarts(cur)
	var out strings.Builder
	out.WriteString(before[:len(before)-len(old)])
	at := 0
	for _, h := range selected {
		// Accept only ranges from the actual diff, in order and at most once.
		for len(changes) > 0 && changes[0].NewStart < h.NewStart && changes[0].NewEnd <= h.NewStart {
			changes = changes[1:]
		}
		if len(changes) == 0 {
			return "", errors.New(loc.GitFileStatusChanged())
		}
		if h != changes[0] {
			part := SelectedLines(changes[:1], h.NewStart, h.NewEnd)
			if len(part) != 1 || part[0] != h {
				return "", errors.New(loc.GitFileStatusChanged())
			}
		}
		changes = changes[1:]
		prefix := old[at:a[h.OldStart]]
		change := cur[b[h.NewStart]:b[h.NewEnd]]
		at = a[h.OldEnd]
		out.WriteString(prefix)
		// A clipped replacement can turn a final, unterminated line into
		// an interior line. Borrow the corresponding break from the side
		// where it exists, so the two lines never run together.
		if prefix != "" && change != "" && lastEnding(prefix) == "" {
			out.WriteString(lastEnding(cur[:b[h.NewStart]]))
		}
		out.WriteString(change)
		if change != "" && at < len(old) && lastEnding(change) == "" {
			out.WriteString(lastEnding(old[:at]))
		}
	}
	out.WriteString(old[at:])
	if out.String() == before {
		return "", errors.New(loc.GitNoChangesAvailable())
	}
	return out.String(), nil
}

// Let Git decide which line endings this path would stage (attributes,
// core.autocrlf, and the existing index all matter). No -w: never put the
// unselected working copy into Git's object database. Decline other conversions.
func cleanLines(ctx context.Context, root, path, text string, args []string) (string, error) {
	hash := func(input, option string) (string, error) {
		cmd := command(ctx, root, append(args, "hash-object", "--stdin", option)...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.Output()
		return gitLines(out), err
	}
	want, err := hash(text, "--path="+path)
	if err != nil {
		return "", err
	}
	candidates := []string{text}
	if strings.Contains(text, "\r\n") {
		candidates = append(candidates, strings.ReplaceAll(text, "\r\n", "\n"))
	}
	for _, candidate := range candidates {
		got, err := hash(candidate, "--no-filters")
		if err != nil {
			return "", err
		}
		if got == want {
			return candidate, nil
		}
	}
	return "", errors.New(loc.GitLineConversion())
}

// StageHunks stages only the specified changes against the exact index and
// saved working copy shown. The editor may omit the file's UTF-8 BOM.
func StageHunks(ctx context.Context, root, path, before, after string, hunks []editor.DiffHunk) error {
	if root == "" || !validPath(path) {
		return errors.New(loc.GitInvalidPath())
	}
	if len(hunks) == 0 {
		return errors.New(loc.GitNoChangesAvailable())
	}
	prefix, err := worktreePrefix(ctx, root)
	if err != nil {
		return err
	}
	if err := checkFilters(ctx, root, path+"\x00"); err != nil {
		return err
	}
	args, err := filterArgs(ctx, root)
	if err != nil {
		return err
	}
	raw, err := disk(root, path)
	if err != nil {
		return err
	}
	if raw != after && strings.TrimPrefix(raw, utf8BOM) != after {
		return errors.New(loc.GitFileStatusChanged())
	}
	if _, err := lineText(raw); err != nil {
		return err
	}
	clean, err := cleanLines(ctx, root, path, raw, args)
	if err != nil {
		return err
	}
	current, err := IndexText(ctx, root, path)
	if err != nil {
		return err
	}
	if current != before {
		return errIndexChanged
	}
	next, err := stagedText(before, clean, hunks)
	if err != nil {
		return err
	}
	name := prefix + path
	patch := editor.DiffPatch(name, name, before, next).Format()
	// The saved file can change while Git is resolving attributes or the
	// patch is being prepared. Don't stage a superseded preview.
	latest, err := disk(root, path)
	if err != nil {
		return err
	}
	if latest != raw {
		return errors.New(loc.GitFileStatusChanged())
	}
	// apply --cached takes the index lock and checks the patch against the
	// index itself. No writes to the working tree, even if Git rejects it.
	cmd := command(ctx, root, append(args, "-c", "apply.ignoreWhitespace=no", "apply", "--cached", "--whitespace=nowarn", "-")...)
	cmd.Stdin = strings.NewReader(patch)
	return runGit(cmd)
}
