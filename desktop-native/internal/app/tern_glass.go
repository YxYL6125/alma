package app

import (
	"encoding/json"
	"math"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Tern-style window glass: a configurable translucent window material
// (solid, clear or Liquid Glass), with its own opacity, pane opacity,
// backdrop blur radius and glass frost. Solid is the default, so the
// existing opaque look is unchanged until the user picks clear or glass.

// WindowMaterial is how the window shows what is behind it.
type WindowMaterial string

const (
	WindowMaterialSolid WindowMaterial = "solid"
	WindowMaterialClear WindowMaterial = "clear"
	WindowMaterialGlass WindowMaterial = "glass"
)

// WindowAppearance is the window's material settings, parsed from
// ui.windowMaterial, ui.windowOpacity, ui.paneOpacity, ui.windowBlur and
// ui.glassFrost.
type WindowAppearance struct {
	Material    WindowMaterial // "solid" (default), "clear", "glass"
	Opacity     float32        // 0..1, from 0..100% (ui.windowOpacity, default 72)
	PaneOpacity float32        // 0..1, from 0..100% (ui.paneOpacity, default 82)
	Blur        int            // 0..100 pt (ui.windowBlur, default 48)
	Frost       float32        // 0..1, from 0..100% (ui.glassFrost, default 50)
}

// The settings keys and defaults of the window material (settings_ui.go
// registers the same values in settingsDefaults).
const (
	glassKeyMaterial    = "ui.windowMaterial"
	glassKeyOpacity     = "ui.windowOpacity"
	glassKeyPaneOpacity = "ui.paneOpacity"
	glassKeyBlur        = "ui.windowBlur"
	glassKeyFrost       = "ui.glassFrost"

	glassDefaultOpacity     = 72
	glassDefaultPaneOpacity = 82
	glassDefaultBlur        = 48
	glassDefaultFrost       = 50
)

// glassDefaults is the appearance when settings leave a field out: solid,
// so a fresh profile looks exactly as before.
var glassDefaults = WindowAppearance{
	Material:    WindowMaterialSolid,
	Opacity:     float32(glassDefaultOpacity) / 100,
	PaneOpacity: float32(glassDefaultPaneOpacity) / 100,
	Blur:        glassDefaultBlur,
	Frost:       float32(glassDefaultFrost) / 100,
}

// glassNum reads a settings number, refusing wrong types, NaN and
// infinities.
func glassNum(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		f = float64(n)
	case int64:
		f = float64(n)
	case json.Number:
		var err error
		if f, err = n.Float64(); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func glassClamp(f, lo, hi float64) float64 { return math.Min(math.Max(f, lo), hi) }

// parseWindowAppearance reads the window appearance from a settings tree
// at the boundary: missing keys, wrong types, NaN, infinities and
// out-of-range values all fall back or clamp safely.
func parseWindowAppearance(tree map[string]any) WindowAppearance {
	cfg := glassDefaults
	if tree == nil {
		return cfg
	}
	uiTree, _ := tree["ui"].(map[string]any)
	if uiTree == nil {
		return cfg
	}
	if s, ok := uiTree["windowMaterial"].(string); ok {
		switch WindowMaterial(s) {
		case WindowMaterialSolid, WindowMaterialClear, WindowMaterialGlass:
			cfg.Material = WindowMaterial(s)
		}
	}
	if v, ok := glassNum(uiTree["windowOpacity"]); ok {
		cfg.Opacity = float32(glassClamp(v, 0, 100) / 100)
	}
	if v, ok := glassNum(uiTree["paneOpacity"]); ok {
		cfg.PaneOpacity = float32(glassClamp(v, 0, 100) / 100)
	}
	if v, ok := glassNum(uiTree["windowBlur"]); ok {
		cfg.Blur = int(math.Round(glassClamp(v, 0, 100)))
	}
	if v, ok := glassNum(uiTree["glassFrost"]); ok {
		cfg.Frost = float32(glassClamp(v, 0, 100) / 100)
	}
	return cfg
}

// glassSurfaceAlphas resolves the surface opacities for cfg: the root
// background, sidebar, chat pane and top chrome. Solid is fully opaque.
// Dark mode uses the opacities as set; light mode lifts each halfway
// toward opaque (Tern's perceptual lift, picker.rs) so dark text on white
// paper stays legible over pale glass.
func glassSurfaceAlphas(cfg WindowAppearance, dark bool) (rootA, sidebarA, paneA, chromeA float32) {
	if cfg.Material == WindowMaterialSolid || cfg.Material == "" {
		return 1, 1, 1, 1
	}
	op := glassClamp(float64(cfg.Opacity), 0, 1)
	pn := glassClamp(float64(cfg.PaneOpacity), 0, 1)
	lift := func(a float64) float32 {
		if dark {
			return float32(a)
		}
		return float32(a + (1-a)*0.5)
	}
	rootA = lift(op)
	sidebarA = lift(pn)
	paneA = lift(pn)
	chromeA = lift(op)
	return
}

// glassRootAlpha is the root box's tint alpha for cfg.
func glassRootAlpha(cfg WindowAppearance, dark bool) float32 {
	rootA, _, _, _ := glassSurfaceAlphas(cfg, dark)
	return rootA
}

// effectiveWindowMaterial is m after the fallbacks: retro themes and the
// system's Reduce Transparency keep opaque surfaces, so nothing becomes
// unreadable.
func (a *App) effectiveWindowMaterial(m WindowMaterial) WindowMaterial {
	if m != WindowMaterialClear && m != WindowMaterialGlass {
		return WindowMaterialSolid
	}
	if w3On() || a.glassReduceTransparency {
		return WindowMaterialSolid
	}
	return m
}

// windowMaterialVibrancy maps a material to the window's MyGo vibrancy,
// falling back to base for solid.
func windowMaterialVibrancy(mat WindowMaterial, base mygo.Vibrancy) mygo.Vibrancy {
	switch mat {
	case WindowMaterialGlass:
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			return mygo.VibrancyGlass
		}
		return mygo.VibrancyNone
	case WindowMaterialClear:
		return mygo.VibrancyNone
	}
	return base
}

// windowMaterialBlur maps a material to the window's background blur
// radius. Only macOS and Windows blur behind the window; Linux and the
// browser stay clear.
func windowMaterialBlur(cfg WindowAppearance, mat WindowMaterial) int {
	if mat == WindowMaterialSolid || runtime.GOOS == "linux" || runtime.GOOS == "js" {
		return 0
	}
	return cfg.Blur
}

// appearanceTree is the settings tree the window appearance reads: the
// Settings window's unsaved edits while it is open, else the saved
// settings or the prefetched launch row.
func (a *App) appearanceTree() map[string]any {
	if s := &a.sw; s.local != nil {
		return s.local
	}
	if t := a.localTree(); t != nil {
		return t
	}
	return a.launchTree
}

// windowAppearance is the current window material settings.
func (a *App) windowAppearance() WindowAppearance {
	return parseWindowAppearance(a.appearanceTree())
}

// MainWindowVibrancy is the material the main window opens with: the
// user's window material over the platform's base (Mica on Windows).
func (a *App) MainWindowVibrancy() mygo.Vibrancy {
	cfg := a.windowAppearance()
	return windowMaterialVibrancy(a.effectiveWindowMaterial(cfg.Material), VbMainVibrancy())
}

// MainWindowBlur is the background blur radius the main window opens with.
func (a *App) MainWindowBlur() int {
	cfg := a.windowAppearance()
	return windowMaterialBlur(cfg, a.effectiveWindowMaterial(cfg.Material))
}

// SettingsWindowVibrancy is the material the Settings window opens with.
func (a *App) SettingsWindowVibrancy() mygo.Vibrancy {
	cfg := a.windowAppearance()
	return windowMaterialVibrancy(a.effectiveWindowMaterial(cfg.Material), mygo.VibrancyNone)
}

// settingsWindowBackground is the Settings window's background before its
// view paints: the existing light/dark color, or clear under a translucent
// material so the blur shows from the first frame.
func (a *App) settingsWindowBackground() string {
	if a.effectiveWindowMaterial(a.windowAppearance().Material) != WindowMaterialSolid {
		return "#00000000"
	}
	return "light-dark(#ffffff, #282c34)"
}

// glassOn reports whether the window behind c shows the translucent
// material: a non-solid material the platform can blur, not a retro
// theme and not Reduce Transparency.
func (a *App) glassOn(c *ui.Context) bool {
	cfg := a.windowAppearance()
	if a.effectiveWindowMaterial(cfg.Material) == WindowMaterialSolid {
		return false
	}
	if c.Preferences().ReduceTransparency {
		return false
	}
	return c.Vibrancy()
}

// glassPalette returns p with its background surfaces' alphas modulated
// for the active window material, keeping text, icons and code at full
// contrast. The returned palette is a copy; solid returns p unchanged.
func (a *App) glassPalette(p *theme.Palette) *theme.Palette {
	cfg := a.windowAppearance()
	mat := a.effectiveWindowMaterial(cfg.Material)
	if mat == WindowMaterialSolid {
		return p
	}
	_, sidebarA, paneA, _ := glassSurfaceAlphas(cfg, p.Dark)
	q := *p
	q.Background = p.Background.Alpha(paneA)
	q.Sidebar = p.Sidebar.Alpha(sidebarA)
	q.ChatUserBg = p.ChatUserBg.Alpha(paneA)
	q.ComposerBg = p.ComposerBg.Alpha(paneA)
	q.Card = p.Card.Alpha(min(1, paneA+0.06))
	q.CodeBlockBg = p.CodeBlockBg.Alpha(min(1, paneA+0.12))
	q.Popover = p.Popover.Alpha(min(1, paneA+0.08))
	q.SidebarAccent = p.SidebarAccent.Alpha(min(1, sidebarA+0.08))
	return &q
}

// glassFrostSigma scales a backdrop blur sigma by ui.glassFrost: 1x at
// the default 50%, lighter frost blurs less and heavier frost more. It
// only applies while a translucent window material is active.
func glassFrostSigma(sigma float32) float32 {
	if !vbGlass {
		return sigma
	}
	return sigma * (0.5 + vbFrost)
}

// syncWindowAppearance applies the window material to every Alma window
// (the main window, Settings and the extra windows). It is a no-op when
// nothing changed, so it can run every frame.
func (a *App) syncWindowAppearance() {
	root := a.nwRoot()
	cfg := root.windowAppearance()
	if s := &a.sw; s.local != nil {
		cfg = parseWindowAppearance(s.local) // live edits of this window's Settings
	}
	if root.glassSyncInit && root.glassApplied == cfg {
		return
	}
	root.glassApplied, root.glassSyncInit = cfg, true
	apply := func(k *App) {
		if k == nil {
			return
		}
		if k != root {
			k.glassApplied, k.glassSyncInit = cfg, true
		}
		k.applyWindowMaterial(cfg)
	}
	apply(root)
	for k := range root.nw.kids {
		apply(k)
	}
}

// glassSetWindow applies a window's material and blur; tests replace it
// to observe the calls without a real window.
var glassSetWindow = func(w *mygo.Window, vib mygo.Vibrancy, blur int) {
	w.SetVibrancy(vib)
	w.SetBackgroundBlur(blur)
	w.Invalidate()
}

// applyWindowMaterial sets a window's vibrancy and background blur from
// cfg.
func (a *App) applyWindowMaterial(cfg WindowAppearance) {
	mat := a.effectiveWindowMaterial(cfg.Material)
	blur := windowMaterialBlur(cfg, mat)
	if w := a.win; w != nil && !w.IsDestroyed() {
		glassSetWindow(w, windowMaterialVibrancy(mat, VbMainVibrancy()), blur)
	}
	if w := a.sw.win; w != nil && !w.IsDestroyed() {
		glassSetWindow(w, windowMaterialVibrancy(mat, mygo.VibrancyNone), blur)
	}
}
