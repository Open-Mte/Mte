package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
)

func TestGitGraphMerge(t *testing.T) {
	graph := buildGitGraph([]gitview.Commit{
		{Hash: "head", Parents: []string{"merge"}, Head: true},
		{Hash: "merge", Parents: []string{"main", "side"}},
		{Hash: "side", Parents: []string{"base"}},
		{Hash: "main", Parents: []string{"base"}},
		{Hash: "base"},
	})
	if !graph[0].head || !graph[1].merge || graph[2].column != 1 || graph[3].column != 0 {
		t.Fatalf("unexpected graph: %+v", graph)
	}
	if graph[2].color == graph[1].color || graph[3].color != graph[1].color {
		t.Fatal("expected a distinct side branch and a continuous first parent")
	}
	want := [][]gitGraphLane{
		{{"merge", 0}},
		{{"main", 0}, {"side", 1}},
		{{"main", 0}, {"base", 1}},
		{{"base", 0}, {"base", 1}},
		nil,
	}
	for i, row := range graph {
		if !slices.Equal(row.out, want[i]) || i > 0 && !slices.Equal(row.in, want[i-1]) {
			t.Errorf("disconnected row %d: %+v", i, row)
		}
	}
}

func TestGitGraphParallelTipsAndOctopus(t *testing.T) {
	commits := []gitview.Commit{
		{Hash: "other", Parents: []string{"next"}},
		{Hash: "current", Head: true, Parents: []string{"start", "extra", "next"}},
		{Hash: "next", Parents: []string{"older"}},
		{Hash: "extra", Parents: []string{"older"}},
		{Hash: "start", Parents: []string{"older"}},
		{Hash: "older", Parents: []string{"beyond-page"}},
	}
	graph := buildGitGraph(commits)
	if graph[0].column == 0 || graph[1].column != 0 || graph[1].color != 0 {
		t.Fatal("the other tip took the current branch's column")
	}
	if len(graph[1].out) != 4 || graph[1].out[1] != graph[0].out[1] ||
		graph[2].column != 1 || graph[3].column != 2 {
		t.Fatalf("octopus merge lost a parent: %+v", graph)
	}
	if !slices.Equal(graph[5].out, []gitGraphLane{{"beyond-page", 0}}) {
		t.Fatal("graph lost a parent at the page boundary")
	}
}

func TestGitGraphExpandedLanes(t *testing.T) {
	rows := buildGitGraph([]gitview.Commit{
		{Hash: "merge", Parents: []string{"main", "branch"}},
		{Hash: "branch", Parents: []string{"main"}},
	})
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			rows[0].draw(nil, false)
			rows[0].draw(nil, true)
			rows[1].draw(nil, false)
		})
	}, 32, 78)
	defer tt.Close()
	tt.SetScale(2)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		img := tt.Image()
		for y := 51; y <= 104; y++ {
			bg := img.RGBAAt(1, y)
			for _, x := range []int{16, 40} {
				if img.RGBAAt(x, y) == bg {
					t.Fatalf("gap at (%d, %d), dark=%t", x, y, dark)
				}
			}
		}
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v, static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
