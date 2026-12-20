//go:build (linux || darwin || freebsd || openbsd || netbsd) && !android && !ios

package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

func printTool() (string, bool) {
	if p, err := exec.LookPath("lp"); err == nil {
		return p, true
	}
	if p, err := exec.LookPath("lpr"); err == nil {
		return p, false
	}
	return "", false
}

// PrintSupported reports whether CUPS's lp or lpr is available.
func PrintSupported() bool {
	p, _ := printTool()
	return p != ""
}

// PrintPDF writes data to a temporary file and sends it to the default CUPS
// printer with lp or lpr. The temporary file is removed when the command exits.
// It returns ErrPrintUnsupported when neither command is installed. This is a
// direct print job; an interactive print dialog is not provided.
func PrintPDF(name string, data []byte) error {
	tool, isLP := printTool()
	if tool == "" {
		return ErrPrintUnsupported
	}
	if len(data) == 0 {
		return errors.New("platform: PrintPDF needs PDF data")
	}
	path, err := writePrintTemp(name, data)
	if err != nil {
		return err
	}
	defer func() { _ = removeFile(path) }()
	args := make([]string, 0, 3)
	if isLP {
		args = append(args, "-t", printNameFromTitle(name))
	}
	args = append(args, path)
	cmd := exec.Command(tool, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("platform: print with %s: %w: %s", tool, err, msg)
		}
		return fmt.Errorf("platform: print with %s: %w", tool, err)
	}
	return nil
}
