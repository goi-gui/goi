//go:build (linux || darwin || freebsd || openbsd || netbsd) && !android

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrintPDFWithFakeLP(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "lp")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$GOI_TEST_PRINT_LOG\"\nfor last; do :; done\n/bin/cat \"$last\" > \"$GOI_TEST_PRINT_DATA\"\nprintf '%s' \"$last\" > \"$GOI_TEST_PRINT_PATH\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "args.txt")
	dataPath := filepath.Join(dir, "data.pdf")
	pathFile := filepath.Join(dir, "path.txt")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOI_TEST_PRINT_LOG", logPath)
	t.Setenv("GOI_TEST_PRINT_DATA", dataPath)
	t.Setenv("GOI_TEST_PRINT_PATH", pathFile)
	if !PrintSupported() {
		t.Fatal("PrintSupported = false with fake lp")
	}
	data := []byte("%PDF-1.4\nfake print bytes")
	if err := PrintPDF("Invoice 1042", data); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(args)), "\n")
	if len(lines) < 3 || lines[0] != "-t" || lines[1] != "Invoice 1042" || !strings.HasSuffix(lines[2], ".pdf") {
		t.Fatalf("lp args = %q", lines)
	}
	got, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("printed data = %q, want %q", got, data)
	}
	printed := strings.TrimSpace(string(mustRead(t, pathFile)))
	if _, err := os.Stat(printed); !os.IsNotExist(err) {
		t.Errorf("temporary print file %s was not removed (err %v)", printed, err)
	}
	if err := PrintPDF("Empty", nil); err == nil {
		t.Error("empty PDF data was accepted")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPrintPDFUnsupportedWithoutTools(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if PrintSupported() {
		t.Fatal("PrintSupported = true without lp/lpr")
	}
	if err := PrintPDF("Doc", []byte("%PDF")); !errors.Is(err, ErrPrintUnsupported) {
		t.Fatalf("PrintPDF = %v, want ErrPrintUnsupported", err)
	}
}
