//go:build goi_dev

package ui

// isDevBuild is true for the development build tag goi adds during goi run and
// goi serve.
func isDevBuild() bool { return true }
