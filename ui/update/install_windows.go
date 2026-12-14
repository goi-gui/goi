//go:build windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func installStaged(exe, staged string) error {
	dir := filepath.Dir(exe)
	script := filepath.Join(dir, ".goi-update.cmd")
	esc := func(s string) string { return strings.ReplaceAll(s, "%", "%%") }
	body := fmt.Sprintf(`@echo off
setlocal
set tries=0
:wait
move /Y "%s" "%s" >NUL 2>NUL
if not errorlevel 1 goto done
set /a tries+=1
if %%tries%% GEQ 60 goto fail
timeout /t 1 /nobreak >NUL
goto wait
:done
start "" "%s"
:fail
del "%%~f0"
`, esc(staged), esc(exe), esc(exe))
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		return err
	}
	cmd := exec.Command("cmd", "/C", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		os.Remove(script)
		return err
	}
	return nil
}
