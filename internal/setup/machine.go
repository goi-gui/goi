package setup

import "github.com/traefik/yaegi/interp"

// machine is the one interpreter every setup file shares. Generated programs
// keep props and store inside their factory, so they have no package globals
// for Yaegi to alias across files.
type machine struct {
	i          *interp.Interpreter
	registered map[string]bool
	data       func(string) (any, bool)
	version    func() uint64
	call       func(string, []any) (any, error)
	set        func(string, any)
	node       func(string, string, []any)
	window     func(string, []any)
	router     func(string, []any) string
}

func newMachine() *machine {
	return &machine{
		i:          interp.New(interp.Options{}),
		registered: map[string]bool{},
	}
}
