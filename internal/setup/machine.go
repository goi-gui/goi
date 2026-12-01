package setup

// machine holds the live-tree callbacks every setup program shares. Each file
// gets its own interpreter: Yaegi stores package globals in one frame per
// interpreter, so two files with `props` and `store` would otherwise write
// each other's slots.
type machine struct {
	data    func(string) (any, bool)
	version func() uint64
	call    func(string, []any) (any, error)
	set     func(string, any)
	node    func(string, string, []any)
	window  func(string, []any)
}

func newMachine() *machine { return &machine{} }
