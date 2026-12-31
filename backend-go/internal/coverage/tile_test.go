package coverage

import "testing"

// Tiles at the equator and at Greenwich end at 0. Rounding may add one row of cells, but must not lose one, and is the same on every processor:
// these are the values of the Java backend.
func TestTilesEndAtZero(t *testing.T) {
	for z := 7; z <= maxZoom; z++ {
		middle := int64(1) << (z - 1)
		for _, grid := range grids {
			north, err := tileBox(z, middle, middle-1, grid)
			if err != nil {
				continue // too fine
			}
			south, _ := tileBox(z, middle-1, middle, grid)
			if north.minY > 0 || north.minY < -1 || north.minX != 0 || south.maxY != -1 || south.maxX < -1 || south.maxX > 0 {
				t.Errorf("zoom %d, grid %d: %+v and %+v", z, grid, north, south)
			}
		}
	}
	if b, _ := tileBox(12, 718, 2047, 250); b.minY != -1 {
		t.Errorf("not rounded as in Java: %+v", b)
	}
}

func TestTileHasEveryCellItTouches(t *testing.T) {
	b, err := tileBox(12, 1206, 1540, 1000)
	if want := (box{1000, -8239, -8229, 4960, 4970}); err != nil || b.minX > want.maxX || b.maxX-b.minX > 11 || b.maxY-b.minY > 11 {
		t.Errorf("got %+v %v", b, err)
	}
	if b, err := tileBox(0, 0, 0, 40000); err != nil || b.minX != -501 || b.maxX != 500 {
		t.Errorf("the world: %+v %v", b, err)
	}
}
