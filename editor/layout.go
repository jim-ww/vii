package editor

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
	for _, c := range l.Children {
		if c.Win == target && l.Dir == dir {
			children = append(children, c, Leaf(nw))
			continue
		}
		children = append(children, c.Split(target, nw, dir))
	}
	return Layout{Dir: l.Dir, Children: children}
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
	for _, c := range l.Children {
		if r := c.Remove(w); r.Win != nil || len(r.Children) > 0 {
			children = append(children, r)
		}
	}
	if len(children) == 1 {
		return children[0]
	}
	return Layout{Dir: l.Dir, Children: children}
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
		pos := r.Y
		for i, c := range l.Children {
			h := r.H / n
			if i == n-1 {
				h = r.Y + r.H - pos
			}
			c.place(Rect{r.X, pos, r.W, h}, out)
			pos += h
		}
		return
	}
	avail := r.W - (n - 1) // separators
	pos := r.X
	for i, c := range l.Children {
		w := avail / n
		if i == n-1 {
			w = r.X + r.W - pos
		}
		c.place(Rect{pos, r.Y, w, r.H}, out)
		pos += w + 1
	}
}
