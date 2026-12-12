package tree

// The floating bar a long press opens: three equal buttons, copy, paste and
// select all.
const (
	SelectionMenuWidth  = 144
	SelectionMenuHeight = 44
)

// SelectionMenuRects returns where the selection bar sits for a field whose box
// is box, and the three button rects inside it. The bar is centred on the field
// and floats above it, dropping below when the field starts too near the top of
// the window. Paint draws these and the input layer hit-tests them, so the two
// never disagree about where a button is.
func SelectionMenuRects(box Rect) (bar Rect, buttons [3]Rect) {
	bar = Rect{W: SelectionMenuWidth, H: SelectionMenuHeight}
	bar.X = box.X + (box.W-SelectionMenuWidth)/2
	if bar.X < 0 {
		bar.X = 0
	}
	if box.Y-SelectionMenuHeight-8 >= 0 {
		bar.Y = box.Y - SelectionMenuHeight - 8
	} else {
		bar.Y = box.Y + box.H + 8
	}
	buttonW := float64(SelectionMenuWidth) / 3
	for i := range buttons {
		buttons[i] = Rect{X: bar.X + float64(i)*buttonW, Y: bar.Y, W: buttonW, H: SelectionMenuHeight}
	}
	return bar, buttons
}
