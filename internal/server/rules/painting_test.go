package rules

import "testing"

func TestPaintingCells(t *testing.T) {
	front := map[[3]int32]bool{}
	for _, cell := range PaintingFrontCells(10, 64, 9, dirNorth, 2, 2) {
		front[cell] = true
	}
	want := map[[3]int32]bool{
		{9, 64, 9}: true, {10, 64, 9}: true, {9, 65, 9}: true, {10, 65, 9}: true,
	}
	if len(front) != len(want) {
		t.Errorf("front cells = %v, want the four of a 2x2", front)
	}
	for cell := range want {
		if !front[cell] {
			t.Errorf("front cells lack %v", cell)
		}
	}

	support := map[[3]int32]bool{}
	for _, cell := range PaintingSupportCells(10, 64, 9, dirNorth, 2, 2) {
		support[cell] = true
	}
	for _, cell := range [...][3]int32{{9, 64, 10}, {10, 64, 10}, {9, 65, 10}, {10, 65, 10}} {
		if !support[cell] {
			t.Errorf("support cells lack the wall cell %v", cell)
		}
	}
	if len(support) != 4 {
		t.Errorf("support cells = %v, want exactly the wall behind the four", support)
	}
}

func TestChoosePaintingKeepsTheLargestThatFit(t *testing.T) {
	candidates := []PaintingCandidate{
		{Variant: 1, Width: 1, Height: 1},
		{Variant: 2, Width: 2, Height: 2},
		{Variant: 3, Width: 3, Height: 3},
	}
	rolls := 0
	chosen, ok := ChoosePainting(candidates, func(PaintingCandidate) bool { return true },
		func(n int) int {
			rolls++
			if n != 1 {
				t.Errorf("pick was offered %d candidates, want the one 3x3", n)
			}
			return 0
		})
	if !ok || chosen.Variant != 3 {
		t.Errorf("chosen = %v, %v; want the 3x3 (variant 3)", chosen, ok)
	}

	survives := map[int32]bool{1: false, 2: true, 3: false}
	candidates = append(candidates, PaintingCandidate{Variant: 4, Width: 4, Height: 1})
	survives[4] = true
	chosen, ok = ChoosePainting(candidates, func(c PaintingCandidate) bool { return survives[c.Variant] },
		func(n int) int {
			if n != 2 {
				t.Errorf("pick was offered %d candidates, want the two of area 4", n)
			}
			return 1
		})
	if !ok || chosen.Variant != 4 {
		t.Errorf("chosen = %v, %v; want the second 4-area (variant 4)", chosen, ok)
	}

	if _, ok := ChoosePainting(candidates[:2], func(PaintingCandidate) bool { return false },
		func(int) int { return 0 }); ok {
		t.Error("a wall nothing fits answers with a painting")
	}
	if rolls != 1 {
		t.Errorf("pick rolled %d times, want once per create", rolls)
	}
}
