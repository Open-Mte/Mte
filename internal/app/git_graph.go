package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
)

const graphColorCount = 6

// A lane tracks one edge until the commit at its other end appears.
// Different lanes can be waiting for the same common ancestor.
type gitGraphLane struct {
	target string
	color  int
}

type gitGraphRow struct {
	hash        string
	column      int
	color       int
	head, merge bool
	in, out     []gitGraphLane
}

func buildGitGraph(commits []gitview.Commit) []gitGraphRow {
	rows := make([]gitGraphRow, len(commits))
	var lanes []gitGraphLane
	// Another branch tip can precede HEAD in topological order.
	headPending := slices.ContainsFunc(commits, func(c gitview.Commit) bool { return c.Head })
	nextColor := 1
	for i, c := range commits {
		r := &rows[i]
		r.hash, r.head, r.merge = c.Hash, c.Head, len(c.Parents) > 1
		r.in, r.column = lanes, -1
		lanes = slices.Clone(lanes)
		for j, edge := range lanes {
			if edge.target == c.Hash {
				if r.column < 0 {
					r.column, r.color = j, edge.color
				}
				lanes[j] = gitGraphLane{}
			}
		}
		// Keep the first parent in the commit's column. New tips and
		// additional parents take vacant columns without shifting live ones.
		free := func() (int, int) {
			col := 0
			if headPending {
				col = 1
			}
			for col < len(lanes) && lanes[col].target != "" {
				col++
			}
			if col == 0 {
				return 0, 0
			}
			color := nextColor
			nextColor = nextColor%(graphColorCount-1) + 1
			return col, color
		}
		if c.Head {
			headPending = false
			r.column, r.color = 0, 0
		} else if r.column < 0 {
			r.column, r.color = free()
		}
		for j, parent := range c.Parents {
			col, color := r.column, r.color
			if j > 0 {
				col, color = free()
			}
			for len(lanes) <= col {
				lanes = append(lanes, gitGraphLane{})
			}
			lanes[col] = gitGraphLane{parent, color}
		}
		for len(lanes) > 0 && lanes[len(lanes)-1].target == "" {
			lanes = lanes[:len(lanes)-1]
		}
		r.out = lanes
	}
	return rows
}

// Bound the graph's width in a narrow sidebar. Both rows touching an
// edge use the same lane count at that boundary, even when it changes.
func graphX(column, count int) float32 {
	return 8 + float32(column)*60/float32(max(5, count-1))
}

func (r gitGraphRow) draw(a *app, continuation bool) {
	n := max(len(r.in), len(r.out), r.column+1)
	width := graphX(n-1, n) + 8
	var path ui.Path
	box := ui.Box().Style(s.Width(width), s.Height(26), s.NoShrink(true)).Draw(func(p *ui.Painter, b ui.Rect) {
		pal := a.palette()
		x, y := b.X+graphX(r.column, n), b.Y+b.H/2
		stroke := func(x1, y1, x2, y2, thickness float32, color int) {
			path.Reset().Cap(ui.ButtCap).MoveTo(x1, y1)
			switch {
			case x1 == x2:
				path.LineTo(x2, y2)
			case y1 == y:
				path.QuadTo(x2, y1, x2, y2)
			case y2 == y:
				path.QuadTo(x1, y2, x2, y2)
			default:
				mid := (y1 + y2) / 2
				path.CubeTo(x1, mid, x2, mid, x2, y2)
			}
			p.StrokePath(&path, thickness, pal.gitGraph[color%len(pal.gitGraph)])
		}
		for col, edge := range r.in {
			if continuation || edge.target == "" {
				continue
			}
			top := b.X + graphX(col, len(r.in))
			if edge.target == r.hash {
				stroke(top, b.Y, x, y, 1, edge.color)
			} else {
				stroke(top, b.Y, b.X+graphX(col, len(r.out)), b.Y+b.H, 1, edge.color)
			}
		}
		for col, edge := range r.out {
			if edge.target == "" {
				continue
			}
			bottom := b.X + graphX(col, len(r.out))
			if continuation {
				thickness := float32(1)
				if col == r.column {
					thickness = 2.5
				}
				stroke(bottom, b.Y, bottom, b.Y+b.H, thickness, edge.color)
			} else if col >= len(r.in) || r.in[col].target == "" || r.in[col].target == r.hash {
				stroke(x, y, bottom, b.Y+b.H, 1, edge.color)
			}
		}
		if continuation {
			return
		}
		dot := func(radius float32, color s.Color) {
			p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, color, radius)
		}
		color := pal.gitGraph[r.color%len(pal.gitGraph)]
		dot(6, pal.panelBG)
		switch {
		case r.head:
			dot(6, color)
			dot(4, pal.panelBG)
		case r.merge:
			dot(5.5, color)
			dot(4.5, pal.panelBG)
			dot(2, color)
		default:
			dot(4.5, color)
		}
	})
	if a != nil && a.theme != nil {
		ui.Watch(a.theme.sig.Get, func(_, prev *themePalette) {
			if prev != nil {
				box.Repaint()
			}
		})
	}
}
