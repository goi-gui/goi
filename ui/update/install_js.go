//go:build js || wasip1

package update

func installStaged(exe, staged string) error {
	return ErrUnsupported
}
