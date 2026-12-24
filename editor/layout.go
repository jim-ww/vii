package editor

import "slices"

// Layout is the arrangement of windows on screen: a window, or a list of
// layouts stacked in rows or placed side by side in columns. It is a
// plain value; the editor owns the current one, and packages can keep
// others and swap them in with SetLayout (tabs).
type Layout struct {
	// Win is set for a leaf.
	Win *Window
	// Dir arranges Children (when Win is nil).
	Dir      Dir
	Children []Layout
	// Weights are the children's relative sizes; nil or mismatched
	// means equal.
	Weights []int
}

// Dir is the direction of a split.
type Dir uint8

const (
	// Rows stacks children top to bottom (:split).
	Rows Dir = iota
	// Columns places children side by side (:vsplit).
	Columns
)

// Leaf returns a layout of one window.
func Leaf(w *Window) Layout { return Layout{Win: w} }

// Windows returns the layout's windows in order: top to bottom, left to
// right.
func (l Layout) Windows() []*Window {
	if l.Win != nil {
		return []*Window{l.Win}
	}
	var ws []*Window
	for _, c := range l.Children {
		ws = append(ws, c.Windows()...)
	}
	return ws
}

// Contains reports whether w is in the layout.
func (l Layout) Contains(w *Window) bool {
	for _, x := range l.Windows() {
		if x == w {
			return true
		}
	}
	return false
}

// Split returns the layout with nw placed next to target: after it, in
// direction dir. A split in the direction of target's parent adds a
// sibling instead of nesting.
func (l Layout) Split(target, nw *Window, dir Dir) Layout {
	if l.Win == target {
		return Layout{Dir: dir, Children: []Layout{l, Leaf(nw)}}
	}
	if l.Win != nil {
		return l
	}
	children := make([]Layout, 0, len(l.Children)+1)
	var weights []int
	ws := l.weights()
	for i, c := range l.Children {
		if c.Win == target && l.Dir == dir {
			// The new window shares the target's space.
			half := max(ws[i]/2, 1)
			children = append(children, c, Leaf(nw))
			weights = append(weights, ws[i]-half, half)
			continue
		}
		children = append(children, c.Split(target, nw, dir))
		weights = append(weights, ws[i])
	}
	return Layout{Dir: l.Dir, Children: children, Weights: weights}
}

// Remove returns the layout without w. A split left with one child is
// replaced by that child. Removing the last window gives an empty layout.
func (l Layout) Remove(w *Window) Layout {
	if l.Win == w {
		return Layout{}
	}
	if l.Win != nil {
		return l
	}
	var children []Layout
	var weights []int
	ws := l.weights()
	for i, c := range l.Children {
		if r := c.Remove(w); r.Win != nil || len(r.Children) > 0 {
			children = append(children, r)
			weights = append(weights, ws[i])
		}
	}
	if len(children) == 1 {
		return children[0]
	}
	return Layout{Dir: l.Dir, Children: children, Weights: weights}
}

// Rect is a screen rectangle in cells.
type Rect struct {
	X, Y, W, H int
}

// place computes each window's rectangle within r. Each window's
// rectangle includes its status line; columns are separated by one cell.
func (l Layout) place(r Rect, out map[*Window]Rect) {
	if l.Win != nil {
		out[l.Win] = r
		return
	}
	n := len(l.Children)
	if n == 0 {
		return
	}
	if l.Dir == Rows {
		sizes := l.sizes(r.H, 2) // a text row and a status line at least
		pos := r.Y
		for i, c := range l.Children {
			c.place(Rect{r.X, pos, r.W, sizes[i]}, out)
			pos += sizes[i]
		}
		return
	}
	sizes := l.sizes(r.W-(n-1), 1) // separators between columns
	pos := r.X
	for i, c := range l.Children {
		c.place(Rect{pos, r.Y, sizes[i], r.H}, out)
		pos += sizes[i] + 1
	}
}

// weights returns the children's weights, equal ones if unset.
func (l Layout) weights() []int {
	if len(l.Weights) == len(l.Children) {
		return l.Weights
	}
	ws := make([]int, len(l.Children))
	for i := range ws {
		ws[i] = 100
	}
	return ws
}

// sizes divides total cells between the children by weight, each getting
// at least least (when there is room); the last takes the rounding.
func (l Layout) sizes(total, least int) []int {
	ws := l.weights()
	sum := 0
	for _, w := range ws {
		sum += max(w, 1)
	}
	out := make([]int, len(ws))
	used := 0
	for i, w := range ws {
		if i == len(ws)-1 {
			out[i] = total - used
			break
		}
		out[i] = total * max(w, 1) / sum
		if total >= least*len(ws) {
			out[i] = max(out[i], least)
		}
		used += out[i]
	}
	// The last one keeps its minimum by taking from the largest.
	if last := len(out) - 1; out[last] < least && total >= least*len(ws) {
		for out[last] < least {
			big := 0
			for i := range out[:last] {
				if out[i] > out[big] {
					big = i
				}
			}
			if out[big] <= least {
				break
			}
			out[big]--
			out[last]++
		}
	}
	return out
}

// Resize returns the layout with w grown by delta cells in direction dir
// (Rows: height, Columns: width), taken from or given to its neighbours
// in the nearest split of that direction. total is that split's size.
func (l Layout) Resize(w *Window, dir Dir, delta, total int) Layout {
	path := l.pathTo(w)
	// The innermost split of the direction containing w.
	for i := len(path) - 1; i >= 0; i-- {
		node := path[i].node
		if node.Dir != dir || len(node.Children) < 2 {
			continue
		}
		ws := slices.Clone(node.weights())
		sum := 0
		for _, x := range ws {
			sum += x
		}
		idx := path[i].child
		// delta cells as weight, at least one unit.
		unit := max(sum*abs(delta)/max(total, 1), 1)
		if delta < 0 {
			unit = -unit
		}
		ws[idx] = max(ws[idx]+unit, 1)
		return l.setWeights(path[:i+1], ws)
	}
	return l
}

// Equalize returns the layout with every split's weights reset.
func (l Layout) Equalize() Layout {
	if l.Win != nil {
		return l
	}
	children := make([]Layout, len(l.Children))
	for i, c := range l.Children {
		children[i] = c.Equalize()
	}
	return Layout{Dir: l.Dir, Children: children}
}

type step struct {
	node  Layout
	child int // index of the child on the way to the window
}

// pathTo returns the splits from the root to w's leaf.
func (l Layout) pathTo(w *Window) []step {
	if l.Win != nil {
		return nil
	}
	for i, c := range l.Children {
		if c.Win == w {
			return []step{{l, i}}
		}
		if p := c.pathTo(w); p != nil {
			return append([]step{{l, i}}, p...)
		}
	}
	return nil
}

// setWeights returns the layout with the split at the end of path given
// weights ws.
func (l Layout) setWeights(path []step, ws []int) Layout {
	if len(path) == 1 {
		l.Weights = ws
		return l
	}
	children := slices.Clone(l.Children)
	children[path[0].child] = children[path[0].child].setWeights(path[1:], ws)
	l.Children = children
	return l
}

// SetSize returns the layout with w's extent in direction dir set to
// size cells, taken from or given to its neighbours in the nearest split
// of that direction in proportion to their sizes; rects are the
// windows' current rectangles.
func (l Layout) SetSize(w *Window, dir Dir, size int, rects func(*Window) Rect) Layout {
	path := l.pathTo(w)
	for i := len(path) - 1; i >= 0; i-- {
		node := path[i].node
		if node.Dir != dir || len(node.Children) < 2 {
			continue
		}
		extent := func(c Layout) int {
			lo, hi := 1<<30, 0
			for _, x := range c.Windows() {
				r := rects(x)
				a, b := r.Y, r.Y+r.H
				if dir == Columns {
					a, b = r.X, r.X+r.W
				}
				lo, hi = min(lo, a), max(hi, b)
			}
			return max(hi-lo, 1)
		}
		idx := path[i].child
		sizes := make([]int, len(node.Children))
		total, others := 0, 0
		for k, c := range node.Children {
			sizes[k] = extent(c)
			total += sizes[k]
			if k != idx {
				others += sizes[k]
			}
		}
		size = min(max(size, 1), total-(len(sizes)-1))
		ws := make([]int, len(sizes))
		for k := range sizes {
			if k == idx {
				ws[k] = size * 100
				continue
			}
			ws[k] = max(sizes[k]*(total-size)*100/max(others, 1), 100)
		}
		return l.setWeights(path[:i+1], ws)
	}
	return l
}

// Swap returns the layout with windows a and b in each other's place.
func (l Layout) Swap(a, b *Window) Layout {
	switch l.Win {
	case nil:
	case a:
		return Leaf(b)
	case b:
		return Leaf(a)
	default:
		return l
	}
	children := make([]Layout, len(l.Children))
	for i, c := range l.Children {
		children[i] = c.Swap(a, b)
	}
	l.Children = children
	return l
}

// parentOf returns the split holding w's leaf directly and w's index in
// it.
func (l Layout) parentOf(w *Window) (Layout, int, bool) {
	path := l.pathTo(w)
	if len(path) == 0 {
		return Layout{}, 0, false
	}
	last := path[len(path)-1]
	return last.node, last.child, true
}

// Rotate returns the layout with the windows of the split holding w
// moved one place down or right (up or left if back); it is unchanged if
// that split holds other splits.
func (l Layout) Rotate(w *Window, back bool) Layout {
	parent, _, ok := l.parentOf(w)
	if !ok {
		return l
	}
	var ws []*Window
	for _, c := range parent.Children {
		if c.Win == nil {
			return l
		}
		ws = append(ws, c.Win)
	}
	rotated := make([]*Window, len(ws))
	for i := range ws {
		j := (i + 1) % len(ws)
		if back {
			j = (i - 1 + len(ws)) % len(ws)
		}
		rotated[j] = ws[i]
	}
	return l.mapLeaves(func(x *Window) *Window {
		for i, y := range ws {
			if x == y {
				return rotated[i]
			}
		}
		return x
	})
}

func (l Layout) mapLeaves(f func(*Window) *Window) Layout {
	if l.Win != nil {
		return Leaf(f(l.Win))
	}
	children := make([]Layout, len(l.Children))
	for i, c := range l.Children {
		children[i] = c.mapLeaves(f)
	}
	l.Children = children
	return l
}

// MoveToEdge returns the layout with w taken out and placed along an
// edge, full width or height: first (top or left) or last, stacked in
// dir.
func (l Layout) MoveToEdge(w *Window, dir Dir, first bool) Layout {
	rest := l.Remove(w)
	if rest.Win == nil && len(rest.Children) == 0 {
		return Leaf(w)
	}
	children := []Layout{rest, Leaf(w)}
	if first {
		children = []Layout{Leaf(w), rest}
	}
	return Layout{Dir: dir, Children: children}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
