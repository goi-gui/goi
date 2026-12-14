package paint

import (
	"strconv"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// stepperIndicatorCenter is where a step's number/check disc sits inside its
// box. Vertical steppers mirror the disc to the right in a RTL window.
func stepperIndicatorCenter(r tree.Rect, vertical, rtl bool) (cx, cy float64) {
	if vertical {
		cx = r.X + tree.StepperIndicator/2
		if rtl {
			cx = r.Right() - tree.StepperIndicator/2
		}
		return cx, r.Y + tree.StepperIndicator/2
	}
	return r.X + r.W/2, r.Y + tree.StepperIndicator/2
}

// paintStepper draws the connector lines behind its Step children.
func (l *List) paintStepper(c *tree.Component, r tree.Rect, clip tree.Rect) {
	st, ok := c.Node().(*tree.Stepper)
	if !ok {
		return
	}
	type stepBox struct {
		step *tree.Step
		rect tree.Rect
	}
	var boxes []stepBox
	for _, k := range st.Base().Kids() {
		step, ok := k.Node().(*tree.Step)
		if !ok || !k.Visible() {
			continue
		}
		b := k.Bounds()
		boxes = append(boxes, stepBox{step: step, rect: tree.Rect{X: r.X + b.X, Y: r.Y + b.Y, W: b.W, H: b.H}})
	}
	vertical := st.Vertical()
	active := st.Current()
	col := l.Theme.Colors
	for i := 0; i+1 < len(boxes); i++ {
		a, b := boxes[i], boxes[i+1]
		color := col.OutlineVariant
		if b.step.Error.Get() {
			color = col.Error
		} else if i < active {
			color = col.Primary
		}
		ax, ay := stepperIndicatorCenter(a.rect, vertical, l.RTL)
		bx, by := stepperIndicatorCenter(b.rect, vertical, l.RTL)
		if vertical {
			if by <= ay {
				continue
			}
			l.fillRect(tree.Rect{X: ax - 1, Y: ay, W: 2, H: by - ay}, color, 0, 0, 0, clip)
			continue
		}
		lo, hi := ax, bx
		if lo > hi {
			lo, hi = hi, lo
		}
		if hi <= lo {
			continue
		}
		l.fillRect(tree.Rect{X: lo, Y: ay - 1, W: hi - lo, H: 2}, color, 0, 0, 0, clip)
	}
}

// paintStep draws one step: its indicator (number, check or error mark), label
// and supporting text. Earlier steps are completed, the active one is filled and
// later ones are outlined.
func (l *List) paintStep(c *tree.Component, r tree.Rect, clip tree.Rect) {
	step, ok := c.Node().(*tree.Step)
	if !ok {
		return
	}
	st, idx := step.ParentStepper()
	active := 0
	vertical := false
	if st != nil {
		active = st.Current()
		vertical = st.Vertical()
	}
	completed := st != nil && idx >= 0 && idx < active
	isActive := st != nil && idx == active
	disabled := step.Disabled.Get()
	errState := step.Error.Get()
	col := l.Theme.Colors
	alpha := 1.0
	if disabled {
		alpha = m3.DisabledOpacity
	}
	cx, cy := stepperIndicatorCenter(r, vertical, l.RTL)
	ind := tree.StepperIndicator
	box := tree.Rect{X: cx - ind/2, Y: cy - ind/2, W: ind, H: ind}

	fill, border := uint32(0), uint32(0)
	borderW := 0.0
	fg := col.OnSurfaceVariant
	iconName := ""
	switch {
	case errState:
		fill, fg, iconName = col.Error, col.OnError, "priority_high"
	case completed:
		fill, fg, iconName = col.Primary, col.OnPrimary, "check"
	case isActive:
		fill, fg = col.Primary, col.OnPrimary
	default:
		border, borderW, fg = col.Outline, 1.5, col.OnSurfaceVariant
	}
	if disabled {
		fill = withAlpha(fill, alpha)
		border = withAlpha(border, alpha)
		fg = withAlpha(fg, alpha)
	}
	l.fillRect(box, fill, ind/2, border, borderW, clip)
	if iconName != "" {
		l.iconIn(iconName, 18, fg, cx, cy, clip)
	} else {
		label := strconv.Itoa(idx + 1)
		if idx < 0 {
			label = "1"
		}
		l.textIn(label, l.style("labelLarge"), fg, box, AlignCenter, clip)
	}

	labelText := step.Label.Get()
	supporting := step.Supporting.Get()
	labelColor := col.OnSurface
	if errState {
		labelColor = col.Error
	} else if !isActive && !completed {
		labelColor = col.OnSurfaceVariant
	}
	supportColor := col.OnSurfaceVariant
	if errState {
		supportColor = col.Error
	}
	if disabled {
		labelColor = withAlpha(labelColor, alpha)
		supportColor = withAlpha(supportColor, alpha)
	}
	labelStyle := l.style("titleSmall")
	supportStyle := l.style("bodySmall")
	if vertical {
		textW := r.W - ind - 20
		if textW < 0 {
			textW = 0
		}
		x := r.X + ind + 16
		align := AlignStart
		if l.RTL {
			x = r.X + 4
			align = AlignEnd
		}
		blockH := tree.StepperLabelLine
		if supporting != "" {
			blockH += tree.StepperSupportLine
		}
		y := r.Y + (r.H-blockH)/2
		l.textIn(labelText, labelStyle, labelColor,
			tree.Rect{X: x, Y: y, W: textW, H: tree.StepperLabelLine}, align, clip)
		if supporting != "" {
			l.textIn(supporting, supportStyle, supportColor,
				tree.Rect{X: x, Y: y + tree.StepperLabelLine, W: textW, H: tree.StepperSupportLine}, align, clip)
		}
		return
	}
	labelY := r.Y + ind + tree.StepperGap
	textBox := tree.Rect{X: r.X + 4, Y: labelY, W: r.W - 8, H: tree.StepperLabelLine}
	l.textIn(labelText, labelStyle, labelColor, textBox, AlignCenter, clip)
	if supporting != "" {
		l.textIn(supporting, supportStyle, supportColor,
			tree.Rect{X: r.X + 4, Y: labelY + tree.StepperLabelLine, W: r.W - 8, H: tree.StepperSupportLine},
			AlignCenter, clip)
	}
}
