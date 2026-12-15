//go:build linux && !android && !js

package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/ncruces/zenity"
)

// ErrDialogCanceled is what a dialog returns when the user dismisses it. Test
// with errors.Is so a wrapped error still matches.
var ErrDialogCanceled = zenity.ErrCanceled

var errNoDialogTool = errors.New("ui: no file dialog available; install xdg-desktop-portal, zenity, kdialog or yad")

// linuxDialogKind is the four dialog operations, shared by the portal path and
// the command-line fallbacks.
type linuxDialogKind int

const (
	linuxOpenFile linuxDialogKind = iota
	linuxOpenFiles
	linuxSaveFile
	linuxOpenFolder
)

func linuxToolAvailable(names ...string) bool {
	for _, name := range names {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

func linuxSessionBusPresent() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	_, err := os.Stat(filepath.Join(dir, "bus"))
	return err == nil
}

// DialogsAvailable reports whether the platform has what the dialogs need. On
// Linux the xdg-desktop-portal FileChooser is preferred; when it is not
// reachable the command-line fallbacks (zenity, matedialog, qarma, kdialog,
// yad) are used.
func DialogsAvailable() bool {
	return linuxSessionBusPresent() || zenity.IsAvailable() || linuxToolAvailable("kdialog", "yad")
}

// portalFilterRule and portalFilter encode the portal filters option,
// a(sa(us)): each filter has a name and (type, pattern) rules, where type 0 is
// a glob pattern.
type portalFilterRule struct {
	Type    uint32
	Pattern string
}

type portalFilter struct {
	Name  string
	Rules []portalFilterRule
}

func portalFilters(filters []FileFilter) []portalFilter {
	out := make([]portalFilter, 0, len(filters))
	for _, f := range filters {
		rules := make([]portalFilterRule, 0, len(f.Patterns))
		for _, p := range f.Patterns {
			if p == "" {
				continue
			}
			rules = append(rules, portalFilterRule{Type: 0, Pattern: p})
		}
		if len(rules) == 0 {
			continue
		}
		name := f.Name
		if name == "" {
			name = "Files"
		}
		out = append(out, portalFilter{Name: name, Rules: rules})
	}
	return out
}

func portalAbsPath(path string) []byte {
	if path == "" {
		return nil
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	b := []byte(path)
	return append(b, 0)
}

var portalSeq atomic.Uint64

var errPortalUnavailable = errors.New("ui: desktop portal unavailable")

// portalFileDialog asks org.freedesktop.portal.FileChooser. used is false when
// no request could be sent so the caller can fall back to a command-line tool.
func portalFileDialog(kind linuxDialogKind, o dialogOptions) (paths []string, used bool, err error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, false, errPortalUnavailable
	}
	defer conn.Close()

	ctx := o.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, true, err
	}

	token := fmt.Sprintf("goi_%d_%d", os.Getpid(), portalSeq.Add(1))
	sender := "unknown"
	for _, name := range conn.Names() {
		if strings.HasPrefix(name, ":") {
			sender = strings.ReplaceAll(strings.TrimPrefix(name, ":"), ".", "_")
			break
		}
	}
	predicted := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)

	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	match := func(path dbus.ObjectPath) error {
		return conn.AddMatchSignal(
			dbus.WithMatchInterface("org.freedesktop.portal.Request"),
			dbus.WithMatchMember("Response"),
			dbus.WithMatchObjectPath(path),
		)
	}
	_ = match(predicted)

	method := "OpenFile"
	title := o.title
	if kind == linuxSaveFile {
		method = "SaveFile"
	}
	if title == "" {
		switch kind {
		case linuxSaveFile:
			title = "Save File"
		case linuxOpenFolder:
			title = "Open Folder"
		default:
			title = "Open File"
		}
	}

	opts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"modal":        dbus.MakeVariant(true),
	}
	if kind == linuxOpenFiles {
		opts["multiple"] = dbus.MakeVariant(true)
	}
	if kind == linuxOpenFolder {
		opts["directory"] = dbus.MakeVariant(true)
	}
	if len(o.filters) > 0 && kind != linuxOpenFolder {
		if pf := portalFilters(o.filters); len(pf) > 0 {
			opts["filters"] = dbus.MakeVariantWithSignature(pf, dbus.SignatureOf(pf))
		}
	}
	dir := o.dir
	if kind == linuxSaveFile && dir == "" && o.filename != "" {
		dir = filepath.Dir(o.filename)
	}
	if dir != "" {
		if b := portalAbsPath(dir); len(b) > 0 {
			opts["current_folder"] = dbus.MakeVariant(b)
		}
	}
	if kind == linuxSaveFile && o.filename != "" {
		opts["current_name"] = dbus.MakeVariant(o.filename)
	}

	portal := conn.Object("org.freedesktop.portal.Desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))
	call := portal.CallWithContext(ctx, "org.freedesktop.portal.FileChooser."+method, 0, platform.ActivePortalParent(), title, opts)
	if call.Err != nil {
		if ctx.Err() != nil {
			return nil, true, ctx.Err()
		}
		// No portal service, or an old portal that cannot serve this call.
		return nil, false, call.Err
	}
	var handle dbus.ObjectPath
	if err := call.Store(&handle); err != nil {
		return nil, false, err
	}
	if handle == "" {
		handle = predicted
	}
	if handle != predicted {
		_ = match(handle)
	}

	for {
		select {
		case sig, ok := <-signals:
			if !ok {
				return nil, true, errors.New("ui: portal signal channel closed")
			}
			if sig == nil || (sig.Path != handle && sig.Path != predicted) {
				continue
			}
			if len(sig.Body) < 2 {
				continue
			}
			code, ok := sig.Body[0].(uint32)
			if !ok {
				continue
			}
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			switch code {
			case 0:
				return portalResultPaths(results), true, nil
			case 1:
				return nil, true, ErrDialogCanceled
			default:
				return nil, true, fmt.Errorf("ui: desktop portal file dialog failed (response %d)", code)
			}
		case <-ctx.Done():
			_ = conn.Object("org.freedesktop.portal.Desktop", handle).
				Call("org.freedesktop.portal.Request.Close", 0).Err
			return nil, true, ctx.Err()
		}
	}
}

func portalResultPaths(results map[string]dbus.Variant) []string {
	v, ok := results["uris"]
	if !ok {
		return nil
	}
	var uris []string
	switch x := v.Value().(type) {
	case []string:
		uris = x
	case []interface{}:
		for _, item := range x {
			if s, ok := item.(string); ok {
				uris = append(uris, s)
			}
		}
	}
	paths := make([]string, 0, len(uris))
	for _, u := range uris {
		if p, err := fileURIToPath(u); err == nil && p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func fileURIToPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("ui: portal returned a non-file URI %q", uri)
	}
	if u.Host != "" && u.Host != "localhost" {
		// A remote file URI cannot be read as a local path directly.
		return "", fmt.Errorf("ui: portal returned a remote file URI %q", uri)
	}
	return filepath.FromSlash(u.Path), nil
}

// fallbackCommand runs one of the command-line dialog tools. Exit status 1 is
// the usual cancel from zenity/kdialog/yad.
func fallbackCommand(ctx context.Context, name string, args []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			// All three tools use a non-zero exit when the user cancels.
			return "", ErrDialogCanceled
		}
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func kdialogStart(o dialogOptions) string {
	if o.dir != "" {
		return o.dir
	}
	if o.filename != "" {
		if dir := filepath.Dir(o.filename); dir != "." {
			return dir
		}
	}
	return "."
}

func kdialogArgs(kind linuxDialogKind, o dialogOptions) []string {
	var args []string
	if o.title != "" {
		args = append(args, "--title", o.title)
	}
	switch kind {
	case linuxOpenFile:
		args = append(args, "--getopenfilename", kdialogStart(o))
	case linuxOpenFiles:
		args = append(args, "--multiple", "--separate-output", "--getopenfilename", kdialogStart(o))
	case linuxSaveFile:
		start := o.location()
		if start == "" {
			start = "."
		}
		args = append(args, "--getsavefilename", start)
	case linuxOpenFolder:
		args = append(args, "--getexistingdirectory", kdialogStart(o))
	}
	if kind != linuxOpenFolder && len(o.filters) > 0 {
		f := o.filters[0]
		if len(f.Patterns) > 0 {
			name := f.Name
			if name == "" {
				name = "Files"
			}
			args = append(args, fmt.Sprintf("%s (%s)", name, strings.Join(f.Patterns, " ")))
		}
	}
	return args
}

func yadArgs(kind linuxDialogKind, o dialogOptions) []string {
	args := []string{"--file"}
	if o.title != "" {
		args = append(args, "--title", o.title)
	}
	switch kind {
	case linuxSaveFile:
		args = append(args, "--save")
	case linuxOpenFolder:
		args = append(args, "--directory")
	case linuxOpenFiles:
		args = append(args, "--multiple", "--separator=\n")
	}
	start := kdialogStart(o)
	if kind == linuxSaveFile {
		if s := o.location(); s != "" {
			start = s
		}
	}
	args = append(args, "--filename", start)
	if kind != linuxOpenFolder {
		for _, f := range o.filters {
			name := f.Name
			if name == "" {
				name = "Files"
			}
			for _, p := range f.Patterns {
				if p != "" {
					args = append(args, "--file-filter", name+"|"+p)
				}
			}
		}
	}
	return args
}

func linuxDialog(kind linuxDialogKind, o dialogOptions) ([]string, error) {
	if paths, used, err := portalFileDialog(kind, o); used {
		if err != nil {
			return nil, err
		}
		return paths, nil
	}
	if zenity.IsAvailable() {
		opts := o.zenityOptions()
		switch kind {
		case linuxOpenFile:
			path, err := zenity.SelectFile(opts...)
			if err != nil {
				return nil, err
			}
			return []string{path}, nil
		case linuxOpenFiles:
			return zenity.SelectFileMultiple(opts...)
		case linuxSaveFile:
			path, err := zenity.SelectFileSave(append(opts, zenity.ConfirmOverwrite())...)
			if err != nil {
				return nil, err
			}
			return []string{path}, nil
		case linuxOpenFolder:
			path, err := zenity.SelectFile(append(opts, zenity.Directory())...)
			if err != nil {
				return nil, err
			}
			return []string{path}, nil
		}
	}
	if linuxToolAvailable("kdialog") {
		out, err := fallbackCommand(o.ctx, "kdialog", kdialogArgs(kind, o))
		if err != nil {
			return nil, err
		}
		if kind == linuxOpenFiles {
			return splitToolLines(out), nil
		}
		return []string{out}, nil
	}
	if linuxToolAvailable("yad") {
		out, err := fallbackCommand(o.ctx, "yad", yadArgs(kind, o))
		if err != nil {
			return nil, err
		}
		if kind == linuxOpenFiles {
			return splitToolLines(out), nil
		}
		return []string{out}, nil
	}
	return nil, errNoDialogTool
}

func splitToolLines(out string) []string {
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			paths = append(paths, line)
		}
	}
	return paths
}

func dialogsReady() error {
	if !DialogsAvailable() {
		return errNoDialogTool
	}
	return nil
}

// OpenFile shows the desktop's open-file dialog and returns the selected path.
// A dismissed dialog returns ErrDialogCanceled.
func OpenFile(opts ...DialogOption) (string, error) {
	if err := dialogsReady(); err != nil {
		return "", err
	}
	paths, err := linuxDialog(linuxOpenFile, newDialogOptions(opts))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrDialogCanceled
	}
	return paths[0], nil
}

// OpenFiles is OpenFile with multiple selection.
func OpenFiles(opts ...DialogOption) ([]string, error) {
	if err := dialogsReady(); err != nil {
		return nil, err
	}
	paths, err := linuxDialog(linuxOpenFiles, newDialogOptions(opts))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, ErrDialogCanceled
	}
	return paths, nil
}

// SaveFile shows the desktop's save-file dialog and returns the chosen path.
// It asks before overwriting an existing file.
func SaveFile(opts ...DialogOption) (string, error) {
	if err := dialogsReady(); err != nil {
		return "", err
	}
	paths, err := linuxDialog(linuxSaveFile, newDialogOptions(opts))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrDialogCanceled
	}
	return paths[0], nil
}

// SaveBytes writes data to the file the user chooses in the save dialog, named
// name, and asks before overwriting. A dismissed dialog returns ErrDialogCanceled.
func SaveBytes(name string, data []byte) error {
	var opts []DialogOption
	if name != "" {
		opts = append(opts, DialogFilename(name))
	}
	path, err := SaveFile(opts...)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("ui: save %s: %w", path, err)
	}
	return nil
}

// OpenFolder shows the desktop's folder dialog and returns the chosen directory.
func OpenFolder(opts ...DialogOption) (string, error) {
	if err := dialogsReady(); err != nil {
		return "", err
	}
	paths, err := linuxDialog(linuxOpenFolder, newDialogOptions(opts))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrDialogCanceled
	}
	return paths[0], nil
}

// zenityOptions translates the wrapper's options for the zenity-library
// fallback (zenity, matedialog or qarma).
func (o dialogOptions) zenityOptions() []zenity.Option {
	var out []zenity.Option
	if o.title != "" {
		out = append(out, zenity.Title(o.title))
	}
	if o.dir != "" || o.filename != "" {
		out = append(out, zenity.Filename(o.location()))
	}
	if len(o.filters) > 0 {
		filters := make(zenity.FileFilters, len(o.filters))
		for i, f := range o.filters {
			filters[i] = zenity.FileFilter{Name: f.Name, Patterns: f.Patterns}
		}
		out = append(out, filters)
	}
	if o.ctx != nil {
		out = append(out, zenity.Context(o.ctx))
	}
	return out
}
