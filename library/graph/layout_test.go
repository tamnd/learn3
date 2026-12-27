package graph

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

var space = Space{Width: 300, Row: 30, Beside: 10, Below: 8, Line: 40}

func TestLay(t *testing.T) {
	// 0 opens 1 and 2, and both open 3. An early box 4 comes directly before 3.
	boxes := []Box{{Width: 80}, {Width: 80}, {Width: 80}, {Width: 80}, {Width: 80, Early: true}}
	height := Lay(space, boxes, [][2]int{{0, 1}, {0, 2}, {1, 3}, {2, 3}, {4, 3}})
	if height != 3*30+2*40 {
		t.Errorf("the height is %v", height)
	}
	for i, y := range []float64{15, 85, 85, 155, 85} {
		if boxes[i].Y != y {
			t.Errorf("the box %d is at the height %v, want %v", i, boxes[i].Y, y)
		}
	}
	if boxes[0].X != 150 || boxes[3].X != 150 {
		t.Errorf("a box alone is at %v and %v", boxes[0].X, boxes[3].X)
	}
	if h := Lay(space, nil, nil); h != 0 {
		t.Errorf("a picture of nothing has the height %v", h)
	}
}

// Two lines that cross in the order of the caller do not cross in the picture.
func TestLayUncrosses(t *testing.T) {
	boxes := make([]Box, 6)
	for i := range boxes {
		boxes[i].Width = 50
	}
	Lay(space, boxes, [][2]int{{0, 5}, {1, 4}, {2, 3}})
	if (boxes[0].X < boxes[1].X) != (boxes[5].X < boxes[4].X) || (boxes[1].X < boxes[2].X) != (boxes[4].X < boxes[3].X) {
		t.Errorf("the lines cross: %+v", boxes)
	}
}

// No box is outside the picture or on another box, each line leads down, and no line is behind a box.
func TestLayByChance(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 7))
	for range 300 {
		boxes := make([]Box, 1+r.IntN(40))
		var lines [][2]int
		for i := range boxes {
			boxes[i] = Box{Width: 30 + 250*r.Float64(), Early: i < 4 && r.IntN(2) == 0}
			for range r.IntN(3) {
				if a := r.IntN(i + 1); a != i && !boxes[i].Early {
					lines = append(lines, [2]int{a, i})
				}
			}
		}
		height := Lay(space, boxes, lines)
		for i, b := range boxes {
			if b.X-b.Width/2 < -.01 || b.X+b.Width/2 > space.Width+.01 || b.Y < 15 || b.Y > height-15 {
				t.Fatalf("the box %+v is outside", b)
			}
			for _, c := range boxes[:i] {
				if b.Y == c.Y && max(b.X, c.X)-min(b.X, c.X) < (b.Width+c.Width)/2+space.Beside-.01 {
					t.Fatalf("the boxes %+v and %+v are too close", b, c)
				}
			}
		}
		for _, l := range lines {
			if boxes[l[0]].Y >= boxes[l[1]].Y {
				t.Fatalf("the line %v leads up", l)
			}
		}
		for i, way := range Ways(space, boxes, lines) {
			from, to := boxes[lines[i][0]], boxes[lines[i][1]]
			if way[0] != [2]float64{from.X, from.Y + 15} || way[len(way)-1] != [2]float64{to.X, to.Y - 15} {
				t.Fatalf("the line from %+v to %+v is %v", from, to, way)
			}
			for j := 1; j < len(way)-1; j += 2 {
				if way[j][0] != way[j+1][0] || way[j][0] < 0 || way[j][0] > space.Width {
					t.Fatalf("the line goes outside or not straight down: %v", way)
				}
				for _, b := range boxes {
					if b.Y > way[j][1] && b.Y < way[j+1][1] && math.Abs(b.X-way[j][0]) < b.Width/2+space.Beside/2-.01 {
						t.Fatalf("the line %v is behind the box %+v", way, b)
					}
				}
			}
		}
	}
}

// The line from 0 to 3 has a full row between its ends, and it takes the gap in the middle of this row.
func TestWays(t *testing.T) {
	boxes := []Box{{Width: 80, X: 150, Y: 15}, {Width: 100, X: 95, Y: 85}, {Width: 100, X: 205, Y: 85}, {Width: 80, X: 150, Y: 155}}
	ways := Ways(space, boxes, [][2]int{{0, 3}, {0, 1}})
	if want := [][2]float64{{150, 30}, {150, 70}, {150, 100}, {150, 140}}; !slices.Equal(ways[0], want) {
		t.Errorf("the line is %v, want %v", ways[0], want)
	}
	if want := [][2]float64{{150, 30}, {95, 70}}; !slices.Equal(ways[1], want) {
		t.Errorf("the short line is %v, want %v", ways[1], want)
	}
}

func TestDirect(t *testing.T) {
	got := Direct([][2]int{{0, 1}, {1, 2}, {0, 2}, {0, 3}, {2, 4}, {0, 4}, {3, 4}})
	if want := [][2]int{{0, 1}, {1, 2}, {0, 3}, {2, 4}, {3, 4}}; !slices.Equal(got, want) {
		t.Errorf("the lines are %v, want %v", got, want)
	}
	if got := Direct(nil); len(got) != 0 {
		t.Errorf("no lines give %v", got)
	}
}
