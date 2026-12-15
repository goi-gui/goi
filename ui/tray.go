package ui

import (
	"fmt"
	"image"
	"image/draw"

	"github.com/goi-gui/goi/internal/platform"
)

// TrayItem is one row of a system tray menu. ID is delivered to the handler
// registered with Window.OnTray; Submenu nests more items; Checked draws a
// check mark; Disabled dims the row.
type TrayItem = platform.TrayItem

// TrayOptions configures SetTrayWithOptions.
type TrayOptions struct {
	Tooltip  string
	HighDPI  bool // upscale small bitmaps 2x for HiDPI tray hosts
	Template bool // convert to a monochrome template silhouette (macOS)
}

// ErrTrayUnsupported is returned by Window.SetTray where the platform has no
// system tray (Android, the browser, or a desktop without a tray host).
var ErrTrayUnsupported = platform.ErrTrayUnsupported

// SetTray installs or replaces the application's system tray icon and menu.
// The icon is a square bitmap, usually 22-64dp; the tooltip is shown on hover.
// Menu item clicks run handlers registered with OnTray on the UI goroutine.
// Calling SetTray again replaces the tray, which is how checked, disabled or
// label changes are refreshed. Passing a nil icon removes the tray.
//
// Tray support follows SDL3's tray implementation: macOS, Windows and Linux
// desktops with a StatusNotifier/tray host; Android and the browser return
// ErrTrayUnsupported. Call it from Bind or another UI-goroutine place.
func (w *Window) SetTray(icon image.Image, tooltip string, items []TrayItem) error {
	return w.SetTrayWithOptions(icon, TrayOptions{Tooltip: tooltip}, items)
}

// SetTrayWithOptions is SetTray with high-DPI upscaling and template-icon
// options. Updating the menu/icon at runtime is done by calling it again or
// with UpdateTrayMenu/SetTrayIcon, which keep the other fields.
func (w *Window) SetTrayWithOptions(icon image.Image, opt TrayOptions, items []TrayItem) error {
	if w == nil || w.tree == nil {
		return fmt.Errorf("%w: no window", ErrTrayUnsupported)
	}
	if icon == nil {
		platform.ClearTray()
		w.trayIcon, w.trayTooltip, w.trayItems = nil, "", nil
		return nil
	}
	pw := w.native()
	if pw == nil {
		return fmt.Errorf("%w: no native window", ErrTrayUnsupported)
	}
	bounds := icon.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return fmt.Errorf("%w: empty icon", ErrTrayUnsupported)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), icon, bounds.Min, draw.Src)
	if opt.HighDPI {
		rgba = upscaleTrayIcon(rgba, 2)
	}
	if opt.Template {
		applyTemplateTrayIcon(rgba)
	}
	err := platform.SetTray(pw, platform.TrayIcon{
		Pix: rgba.Pix, W: rgba.Bounds().Dx(), H: rgba.Bounds().Dy(),
	}, opt.Tooltip, items, w.traySelected)
	if err == nil {
		w.trayIcon = cloneRGBA(rgba)
		w.trayTooltip = opt.Tooltip
		w.trayItems = append([]TrayItem(nil), items...)
	}
	return err
}

// UpdateTrayMenu replaces the menu of the installed tray while keeping its
// icon and tooltip.
func (w *Window) UpdateTrayMenu(items []TrayItem) error {
	if w == nil || w.trayIcon == nil {
		return fmt.Errorf("%w: no tray icon", ErrTrayUnsupported)
	}
	return w.SetTray(w.trayIcon, w.trayTooltip, items)
}

// SetTrayIcon replaces the tray icon while keeping the current menu/tooltip.
func (w *Window) SetTrayIcon(icon image.Image) error {
	if w == nil || w.trayIcon == nil {
		return fmt.Errorf("%w: no tray icon", ErrTrayUnsupported)
	}
	return w.SetTray(icon, w.trayTooltip, w.trayItems)
}

// upscaleTrayIcon enlarges an icon by an integer factor with bilinear sampling
// so tray hosts that expect 2x assets do not show a blurry 16px bitmap.
func upscaleTrayIcon(src *image.RGBA, factor int) *image.RGBA {
	if factor <= 1 || src == nil || src.Rect.Dx() <= 0 || src.Rect.Dy() <= 0 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w*factor, h*factor))
	for y := 0; y < h*factor; y++ {
		sy := (float64(y)+0.5)/float64(factor) - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(h-1) {
			sy = float64(h - 1)
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= h {
			y1 = h - 1
		}
		fy := sy - float64(y0)
		for x := 0; x < w*factor; x++ {
			sx := (float64(x)+0.5)/float64(factor) - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(w-1) {
				sx = float64(w - 1)
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= w {
				x1 = w - 1
			}
			fx := sx - float64(x0)
			dst := out.Pix[y*out.Stride+x*4:]
			for k := 0; k < 4; k++ {
				a := float64(src.Pix[y0*src.Stride+x0*4+k])*(1-fx) + float64(src.Pix[y0*src.Stride+x1*4+k])*fx
				b := float64(src.Pix[y1*src.Stride+x0*4+k])*(1-fx) + float64(src.Pix[y1*src.Stride+x1*4+k])*fx
				dst[k] = uint8(a*(1-fy) + b*fy + 0.5)
			}
		}
	}
	return out
}

// applyTemplateTrayIcon turns an RGBA icon into a macOS template silhouette:
// RGB becomes black and alpha keeps the shape, so the system tints it for light
// and dark menu bars. SDL has no direct template flag, so this is the portable
// approximation.
func applyTemplateTrayIcon(img *image.RGBA) {
	if img == nil {
		return
	}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 0, 0, 0
	}
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	out := image.NewRGBA(src.Rect)
	copy(out.Pix, src.Pix)
	return out
}

// ClearTray removes the system tray icon and menu, if one is installed.
func (w *Window) ClearTray() {
	if w == nil {
		return
	}
	w.trayIcon, w.trayTooltip, w.trayItems = nil, "", nil
	platform.ClearTray()
}

// OnTray registers fn for the tray menu item with the given ID and returns an
// unsubscribe function. Bind clears registrations, so register handlers inside
// Bind together with SetTray.
func (w *Window) OnTray(id string, fn func()) (off func()) {
	if w == nil || id == "" || fn == nil {
		return func() {}
	}
	w.trayMu.Lock()
	if w.trayHandlers == nil {
		w.trayHandlers = map[string]func(){}
	}
	w.trayHandlers[id] = fn
	w.trayMu.Unlock()
	return func() {
		w.trayMu.Lock()
		if w.trayHandlers != nil {
			delete(w.trayHandlers, id)
		}
		w.trayMu.Unlock()
	}
}

// traySelected is the platform callback for a tray item click; like native
// menu clicks it queues the handler on the UI goroutine.
func (w *Window) traySelected(id string) {
	invoke := func() {
		w.trayMu.Lock()
		fn := w.trayHandlers[id]
		w.trayMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if w != nil && w.app != nil {
		w.app.Post(invoke)
		return
	}
	invoke()
}
