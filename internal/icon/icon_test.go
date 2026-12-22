package icon

import "testing"

// The picture has to fill its canvas at every size: all four edges solid in the
// middle, and the corners still rounded off.
func TestIconFillsItsCanvas(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64, 128, 256} {
		p := Draw(size)
		at := func(x, y int) byte { return p[y*size+x][3] }
		mid, last := size/2, size-1
		for _, e := range [][2]int{{mid, 0}, {mid, last}, {0, mid}, {last, mid}} {
			if a := at(e[0], e[1]); a != 255 {
				t.Errorf("%d pixels: the edge at %v has alpha %d, want 255", size, e, a)
			}
		}
		for _, c := range [][2]int{{0, 0}, {last, 0}, {0, last}, {last, last}} {
			if a := at(c[0], c[1]); a != 0 {
				t.Errorf("%d pixels: the corner at %v has alpha %d, want 0", size, c, a)
			}
		}
	}
}
