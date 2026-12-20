//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// PrintSupported reports whether PowerShell is available for the print verb.
func PrintSupported() bool {
	_, err := exec.LookPath("powershell")
	if err == nil {
		return true
	}
	_, err = exec.LookPath("powershell.exe")
	return err == nil
}

// PrintPDF writes data to a temporary PDF and asks Windows to run the PDF
// viewer's Print verb through PowerShell. The temporary file is removed after
// a short delay because the viewer may open it asynchronously.
func PrintPDF(name string, data []byte) error {
	if len(data) == 0 {
		return errors.New("platform: PrintPDF needs PDF data")
	}
	shell := "powershell"
	if p, err := exec.LookPath("powershell"); err == nil {
		shell = p
	} else if p, err := exec.LookPath("powershell.exe"); err == nil {
		shell = p
	} else {
		return ErrPrintUnsupported
	}
	path, err := writePrintTemp(name, data)
	if err != nil {
		return err
	}
	escaped := strings.ReplaceAll(path, `'`, `''`)
	cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command",
		"Start-Process -FilePath '"+escaped+"' -Verb Print")
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = removeFile(path)
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("platform: print with Windows: %w: %s", err, msg)
		}
		return fmt.Errorf("platform: print with Windows: %w", err)
	}
	// The print verb returns quickly and the viewer reads the file after this
	// process exits; a detached helper removes it shortly afterwards.
	go func() {
		if cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
			"Start-Sleep -Seconds 5; Remove-Item -LiteralPath '"+escaped+"' -ErrorAction SilentlyContinue"); cmd != nil {
			_ = cmd.Run()
		}
	}()
	return nil
}
