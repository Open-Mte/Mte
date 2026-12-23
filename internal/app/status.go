package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
)

func formatSize(n int) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.2f KiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
}

func fileSizeView(d *document) {
	buf := d.edit.Buffer
	type revision struct {
		version  uint64
		encoding textfile.Encoding
		ending   string
	}
	current := ui.NewMemo(func() revision {
		return revision{d.contentVersion(), d.encoding.Get(), d.endingBytes()}
	})
	// The buffer is UTF-8 with LF endings. Only transcoding or mixed
	// endings require measuring a full snapshot on a worker.
	ui.Show(func() bool {
		r := current.Get()
		return r.ending == "" || (r.encoding != textfile.UTF8 && r.encoding != textfile.UTF8BOM)
	}, func() {
		size := ui.NewAsync(current.Get, func(_ context.Context, r revision) (string, error) {
			n, err := textfile.EncodedSize(buf.Snapshot(), r.encoding)
			if err != nil {
				return "—", nil
			}
			return formatSize(n), nil
		})
		ui.Text(size.Get).Style(s.NoWrap(true))
	}, func() {
		ui.Text(func() string {
			r := current.Get()
			n := buf.Len()
			if r.encoding == textfile.UTF8BOM {
				n += len("\ufeff")
			}
			if r.ending == "\r\n" {
				n += buf.LineCount() - 1
			}
			return formatSize(n)
		}).Style(s.NoWrap(true))
	})
}

// Match the editor's IndentDetect sample at load time. Typing or pasting
// a block does not change how the rest of the file is indented.
func fileIndent(buf *editor.Buffer) editor.Indentation {
	sample := buf.Slice(0, min(buf.Len(), 64<<10))
	ind := editor.DetectIndent(sample)
	width, hardTabs := 4, false
	if lang := buf.Language(); lang != nil {
		hardTabs = lang.HardTabs
		if lang.TabSize > 0 {
			width = lang.TabSize
		}
	}
	if ind.Style == editor.IndentTabs || hardTabs && (ind.Style == editor.IndentAuto || preferTabs(sample)) {
		return editor.Indentation{Style: editor.IndentTabs, Width: width}
	}
	if ind.Width > 0 {
		width = ind.Width
	}
	return editor.Indentation{Style: editor.IndentSpaces, Width: width}
}

// Unlike DetectIndent, the editor gives tabs extra weight for languages
// such as Go. Ignore blank lines and the common " *" comment prefix.
func preferTabs(sample string) bool {
	tabs, spaces := 0, 0
	for line := range strings.SplitSeq(sample, "\n") {
		body := strings.TrimLeft(line, " \t")
		lead := line[:len(line)-len(body)]
		if body == "" || lead == "" || lead == " " && body[0] == '*' {
			continue
		}
		if strings.Contains(lead, "\t") {
			tabs++
		} else {
			spaces++
		}
	}
	return tabs > 0 && spaces <= 2*tabs
}

func indentLabel(ind editor.Indentation) string {
	if ind.Style == editor.IndentTabs {
		return loc.StatusTabs(strconv.Itoa(ind.Width))
	}
	return loc.StatusSpaces(strconv.Itoa(ind.Width))
}
