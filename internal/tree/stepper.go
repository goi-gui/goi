package tree

// Stepper is a wizard or progress sequence of Step children. Active is the
// zero-based current step; earlier steps are drawn completed and later ones
// upcoming. A press on a step emits Select with its index; with Linear true
// (the default) only steps up to the current one can be picked.
type Stepper struct {
	Component
	Active      Prop[float64]
	Orientation Prop[string]
	Linear      Prop[bool]
}

// Kind implements Node.
func (*Stepper) Kind() string { return "Stepper" }

func (s *Stepper) namedProps() []NamedProp {
	b := &s.NodeBase
	return append(s.propsExcept("Stepper", "active", "orientation", "linear"),
		NumberProp(b, "active", DirtyPaint, &s.Active),
		EnumProp(b, "orientation", DirtyLayout, &s.Orientation, []string{"horizontal", "vertical"}),
		BoolProp(b, "linear", DirtyPaint, &s.Linear),
	)
}

// Step is one row of a Stepper. Label and Supporting are its text; Error and
// Disabled paint its state.
type Step struct {
	Component
}

// Kind implements Node.
func (*Step) Kind() string { return "Step" }

func (s *Step) namedProps() []NamedProp { return s.props("Step") }

// Stepper layout constants, shared by layout and paint.
const (
	StepperIndicator   = 28.0
	StepperGap         = 8.0
	StepperLabelLine   = 20.0
	StepperSupportLine = 16.0
	StepperVerticalPad = 12.0
)

// BoxHeight is the height a Step needs in a horizontal or vertical Stepper.
func (s *Step) BoxHeight(vertical bool) float64 {
	if s == nil {
		return StepperIndicator + StepperGap + StepperLabelLine
	}
	if vertical {
		h := StepperLabelLine
		if s.Supporting.Get() != "" {
			h += StepperSupportLine
		}
		if h < StepperIndicator {
			h = StepperIndicator
		}
		return h + StepperVerticalPad
	}
	h := StepperIndicator + StepperGap + StepperLabelLine
	if s.Supporting.Get() != "" {
		h += StepperSupportLine
	}
	return h
}

// Vertical reports whether the Stepper runs top to bottom.
func (s *Stepper) Vertical() bool { return s != nil && s.Orientation.Get() == "vertical" }

// StepCount is the number of Step children.
func (s *Stepper) StepCount() int {
	if s == nil {
		return 0
	}
	n := 0
	for _, k := range s.Base().Kids() {
		if _, ok := k.Node().(*Step); ok {
			n++
		}
	}
	return n
}

// Current is the active step clamped into range; with no steps it is 0.
func (s *Stepper) Current() int {
	if s == nil {
		return 0
	}
	n := s.StepCount()
	cur := int(s.Active.Get() + 0.5)
	if cur < 0 {
		cur = 0
	}
	if n > 0 && cur >= n {
		cur = n - 1
	}
	return cur
}

// StepClickable reports whether Step index may be picked by a press. A disabled
// step is never clickable; a linear stepper blocks steps after the current one.
func (s *Stepper) StepClickable(index int, disabled bool) bool {
	if s == nil || disabled || index < 0 || index >= s.StepCount() {
		return false
	}
	if s.Linear.Get() && index > s.Current() {
		return false
	}
	return true
}

// SelectStep picks a step when allowed, updates Active and emits Select.
func (s *Stepper) SelectStep(index int, disabled bool) bool {
	if !s.StepClickable(index, disabled) {
		return false
	}
	if index != s.Current() {
		s.Active.Set(float64(index))
	}
	s.Select.Emit(index)
	return true
}

// ParentStepper returns the enclosing Stepper and this step's index among its
// Step children, or nil and -1.
func (s *Step) ParentStepper() (*Stepper, int) {
	if s == nil || s.Base().Parent() == nil {
		return nil, -1
	}
	parent := s.Base().Parent()
	if parent == nil {
		return nil, -1
	}
	p := parent.Base()
	st, ok := p.Node().(*Stepper)
	if !ok {
		return nil, -1
	}
	idx := 0
	for _, k := range p.Kids() {
		if _, ok := k.Node().(*Step); !ok {
			continue
		}
		if k == s.Base() {
			return st, idx
		}
		idx++
	}
	return st, -1
}

func newStepper() *Stepper {
	return &Stepper{
		Component:   newComponent(),
		Active:      newProp(nil, "active", DirtyPaint, 0.0),
		Orientation: newProp(nil, "orientation", DirtyLayout, "horizontal"),
		Linear:      newProp(nil, "linear", DirtyPaint, true),
	}
}
