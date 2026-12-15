package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrPrintUnsupported reports a platform or environment without a print path.
var ErrPrintUnsupported = errors.New("platform: printing is not available")

// writePrintTemp stores data in a temporary PDF named after name so a print
// helper can open it. The caller removes the file when the print call returns.
func writePrintTemp(name string, data []byte) (string, error) {
	base := strings.TrimSpace(name)
	base = strings.TrimSuffix(strings.TrimSuffix(base, ".pdf"), ".PDF")
	if base == "" {
		base = "document"
	}
	var b strings.Builder
	for _, r := range base {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.TrimSpace(b.String())
	if clean == "" {
		clean = "document"
	}
	f, err := os.CreateTemp("", "goi-print-"+clean+"-*.pdf")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// printNameFromTitle returns the job title a platform print helper receives.
func printNameFromTitle(title string) string {
	title = strings.TrimSpace(title)
	title = strings.TrimSuffix(strings.TrimSuffix(title, ".pdf"), ".PDF")
	if title == "" {
		return "document"
	}
	return title
}

func removeFile(path string) error { return os.Remove(path) }

var _ = filepath.Base
