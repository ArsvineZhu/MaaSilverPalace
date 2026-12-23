package contract

// AnchorMode defines how 1280x720 reference coordinates map onto non-16:9 viewports.
type AnchorMode string

const (
	AnchorLeft         AnchorMode = "left"
	AnchorCenter       AnchorMode = "center"
	AnchorRight        AnchorMode = "right"
	AnchorProportional AnchorMode = "proportional"
)

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (r Rect) Right() int  { return r.X + r.W }
func (r Rect) Bottom() int { return r.Y + r.H }
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

func (r Rect) Center() Point {
	return Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (r Rect) Intersects(other Rect) bool {
	if r.Empty() || other.Empty() {
		return false
	}
	return r.X < other.Right() && r.Right() > other.X && r.Y < other.Bottom() && r.Bottom() > other.Y
}

func RectFromArray(arr [4]int) Rect {
	return Rect{X: arr[0], Y: arr[1], W: arr[2], H: arr[3]}
}

func (r Rect) ToArray() [4]int {
	return [4]int{r.X, r.Y, r.W, r.H}
}
