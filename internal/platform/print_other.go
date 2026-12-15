//go:build js || wasip1 || android

package platform

// PrintSupported reports that this platform has no native print bridge yet.
func PrintSupported() bool { return false }

// PrintPDF returns ErrPrintUnsupported; browsers download via ui.Print and
// Android currently uses SavePDF/SaveBytes until a print framework bridge lands.
func PrintPDF(name string, data []byte) error { return ErrPrintUnsupported }
