package vision

import (
	"cmp"
	"slices"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type Component struct {
	Area      int
	CentroidX float64
	CentroidY float64
	Box       contract.Rect
}

// ConnectedComponents8 labels 8-connected foreground pixels (mask[i] != 0), filters by minArea,
// and returns components sorted descending by area.
func ConnectedComponents8(mask []uint8, w, h, minArea int) []Component {
	if w <= 0 || h <= 0 || len(mask) < w*h {
		return nil
	}
	visited := make([]uint8, w*h)
	queue := make([]int, 0, 256)
	var out []Component

	for y := range h {
		rowOff := y * w
		for x := range w {
			start := rowOff + x
			if mask[start] == 0 || visited[start] != 0 {
				continue
			}
			visited[start] = 1
			queue = append(queue[:0], start)
			var sumX, sumY, area int
			minX, maxX := x, x
			minY, maxY := y, y

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cy := cur / w
				cx := cur - cy*w
				area++
				sumX += cx
				sumY += cy
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}

				for dy := -1; dy <= 1; dy++ {
					ny := cy + dy
					if ny < 0 || ny >= h {
						continue
					}
					nRow := ny * w
					for dx := -1; dx <= 1; dx++ {
						if dx == 0 && dy == 0 {
							continue
						}
						nx := cx + dx
						if nx < 0 || nx >= w {
							continue
						}
						nIdx := nRow + nx
						if mask[nIdx] != 0 && visited[nIdx] == 0 {
							visited[nIdx] = 1
							queue = append(queue, nIdx)
						}
					}
				}
			}

			if area >= max(minArea, 1) {
				out = append(out, Component{
					Area:      area,
					CentroidX: float64(sumX) / float64(area),
					CentroidY: float64(sumY) / float64(area),
					Box:       contract.Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1},
				})
			}
		}
	}
	slices.SortFunc(out, func(a, b Component) int {
		return cmp.Compare(b.Area, a.Area)
	})
	return out
}
