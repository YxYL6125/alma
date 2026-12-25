//go:build darwin

package darwin

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Background blur behind a window, through CoreGraphics's private
// CGSSetWindowBackgroundBlurRadius: WindowServer blurs what is behind the
// window's transparent parts by the radius in points, shaped to the
// window's rounded corners. Both symbols are looked up at runtime through
// purego; where they are missing (or renamed by a later macOS) the blur is
// a no-op rather than a crash.
var (
	blurOnce        sync.Once
	blurConn        func() uint32
	blurSetRadius   func(conn uint32, windowNumber, radius int) int32
	msgColorWhiteAl func(cls id, s objc.SEL, white, alpha float64) id
)

func loadBackgroundBlur() {
	blurOnce.Do(func() {
		libs := make([]uintptr, 0, 2)
		if lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW); err == nil {
			libs = append(libs, lib)
		} else if libCG != 0 {
			libs = append(libs, libCG)
		}
		// The private framework WindowServer's blur lives in on some releases.
		if lib, err := purego.Dlopen("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight", purego.RTLD_GLOBAL|purego.RTLD_NOW); err == nil {
			libs = append(libs, lib)
		}
		var conn, set uintptr
		for _, lib := range libs {
			if conn == 0 {
				conn, _ = purego.Dlsym(lib, "CGSDefaultConnectionForThread")
			}
			if set == 0 {
				set, _ = purego.Dlsym(lib, "CGSSetWindowBackgroundBlurRadius")
			}
		}
		if conn != 0 {
			purego.RegisterFunc(&blurConn, conn)
		}
		if set != 0 {
			purego.RegisterFunc(&blurSetRadius, set)
		}
		if msgSendAddr != 0 && msgColorWhiteAl == nil {
			purego.RegisterFunc(&msgColorWhiteAl, msgSendAddr)
		}
	})
}

// cgsSetBackgroundBlur asks WindowServer to blur behind windowNumber by
// radius points, or to stop blurring when radius is 0.
func cgsSetBackgroundBlur(windowNumber, radius int) {
	loadBackgroundBlur()
	if blurConn == nil || blurSetRadius == nil || windowNumber == 0 {
		return
	}
	blurSetRadius(blurConn(), windowNumber, radius)
}

// SetBackgroundBlur blurs what is behind the window by radius points
// (clamped to 0..100). With no effect view behind the content the window
// drops its opaque backing for a near-clear one so WindowServer shapes the
// blur to the rounded corners; returning to 0 restores the solid window
// when nothing else keeps it translucent.
func (w *window) SetBackgroundBlur(radius int) {
	radius = min(max(radius, 0), 100)
	if w.closed || w.win == 0 {
		return
	}
	w.blurRadius = radius
	cgsSetBackgroundBlur(sendInt(w.win, "windowNumber"), radius)
	w.applyBlurBacking()
}

// applyBlurBacking keeps the window's own backing in step with its blur
// and material: non-opaque with a near-clear color while a background blur
// is on and no effect view shows, opaque again once the blur is off and
// nothing else asks for a see-through window.
func (w *window) applyBlurBacking() {
	if w.closed || w.win == 0 {
		return
	}
	// A flyout or popover draws its own card; leave its backing alone.
	if w.popover != 0 {
		return
	}
	switch {
	case w.blurRadius > 0 && w.effect == 0:
		// Near-clear rather than fully clear, as Tern does: an opaque=false
		// window with a clear color lets WindowServer round the blur.
		send(w.win, "setOpaque:", 0)
		withPool(func() {
			if msgColorWhiteAl == nil {
				return
			}
			c := msgColorWhiteAl(class("NSColor"), sel("colorWithWhite:alpha:"), 1.0, 0.001)
			send(w.win, "setBackgroundColor:", uintptr(c))
		})
	case w.blurRadius == 0 && w.effect == 0 && !w.opts.Transparent && !w.square && w.radius == 0:
		// Back to solid. A rounded window (radius > 0, or square corners
		// later) keeps its clear window with the content view's layer
		// color, which roundContent set up.
		send(w.win, "setOpaque:", 1)
		withPool(func() {
			if w.opts.BackgroundColor != nil {
				send(w.win, "setBackgroundColor:", uintptr(nsColor(*w.opts.BackgroundColor)))
				return
			}
			send(w.win, "setBackgroundColor:", uintptr(send(class("NSColor"), "windowBackgroundColor")))
		})
	}
}
