package app

import (
	"math"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestTernGlassParse(t *testing.T) {
	if got := parseWindowAppearance(nil); got != glassDefaults {
		t.Fatalf("nil tree = %+v, want defaults %+v", got, glassDefaults)
	}
	if got := parseWindowAppearance(map[string]any{"ui": "nope"}); got != glassDefaults {
		t.Fatalf("wrong ui type = %+v, want defaults", got)
	}
	// Wrong types, NaN and infinities fall back to the defaults.
	bad := parseWindowAppearance(map[string]any{"ui": map[string]any{
		"windowMaterial": 42,
		"windowOpacity":  "half",
		"paneOpacity":    math.NaN(),
		"windowBlur":     math.Inf(1),
		"glassFrost":     []any{1},
	}})
	if bad != glassDefaults {
		t.Fatalf("bad types = %+v, want defaults %+v", bad, glassDefaults)
	}
	// Out-of-range values clamp.
	lo := parseWindowAppearance(map[string]any{"ui": map[string]any{
		"windowOpacity": -50, "paneOpacity": -1, "windowBlur": -9, "glassFrost": -3,
	}})
	if lo.Material != WindowMaterialSolid || lo.Opacity != 0 || lo.PaneOpacity != 0 || lo.Blur != 0 || lo.Frost != 0 {
		t.Fatalf("low clamp = %+v", lo)
	}
	hi := parseWindowAppearance(map[string]any{"ui": map[string]any{
		"windowMaterial": "glass", "windowOpacity": 250, "paneOpacity": 101, "windowBlur": 999, "glassFrost": 250,
	}})
	if hi.Material != WindowMaterialGlass || hi.Opacity != 1 || hi.PaneOpacity != 1 || hi.Blur != 100 || hi.Frost != 1 {
		t.Fatalf("high clamp = %+v", hi)
	}
	// Valid values, with blur rounded to a whole point.
	ok := parseWindowAppearance(map[string]any{"ui": map[string]any{
		"windowMaterial": "clear", "windowOpacity": float64(50), "paneOpacity": float64(60),
		"windowBlur": 47.6, "glassFrost": float64(25),
	}})
	if ok.Material != WindowMaterialClear || ok.Opacity != 0.5 || ok.PaneOpacity != 0.6 || ok.Blur != 48 || ok.Frost != 0.25 {
		t.Fatalf("valid = %+v", ok)
	}
	// Unknown material names stay solid.
	if got := parseWindowAppearance(map[string]any{"ui": map[string]any{"windowMaterial": "liquid"}}); got.Material != WindowMaterialSolid {
		t.Fatalf("unknown material = %q, want solid", got.Material)
	}
}

func TestTernGlassAlphas(t *testing.T) {
	solid := WindowAppearance{Material: WindowMaterialSolid, Opacity: 0.4, PaneOpacity: 0.6}
	for _, dark := range []bool{false, true} {
		if r, s, p, c := glassSurfaceAlphas(solid, dark); r != 1 || s != 1 || p != 1 || c != 1 {
			t.Errorf("solid dark=%v alphas = %v %v %v %v, want 1 1 1 1", dark, r, s, p, c)
		}
	}
	// Dark uses the opacities as set.
	cfg := WindowAppearance{Material: WindowMaterialGlass, Opacity: 0.4, PaneOpacity: 0.6}
	if r, s, p, c := glassSurfaceAlphas(cfg, true); !ternNear(r, 0.4) || !ternNear(s, 0.6) || !ternNear(p, 0.6) || !ternNear(c, 0.4) {
		t.Errorf("dark alphas = %v %v %v %v", r, s, p, c)
	}
	// Light lifts each halfway toward opaque (Tern's perceptual lift).
	if r, s, p, c := glassSurfaceAlphas(cfg, false); !ternNear(r, 0.7) || !ternNear(s, 0.8) || !ternNear(p, 0.8) || !ternNear(c, 0.7) {
		t.Errorf("light alphas = %v %v %v %v", r, s, p, c)
	}
	// Clear follows the same math as glass.
	cfg.Material = WindowMaterialClear
	if r, s, p, c := glassSurfaceAlphas(cfg, true); !ternNear(r, 0.4) || !ternNear(s, 0.6) || !ternNear(p, 0.6) || !ternNear(c, 0.4) {
		t.Errorf("clear dark alphas = %v %v %v %v", r, s, p, c)
	}
	// Out-of-range opacities clamp to 0..1 before the lift.
	wild := WindowAppearance{Material: WindowMaterialClear, Opacity: 3, PaneOpacity: -1}
	if r, s, p, c := glassSurfaceAlphas(wild, true); !ternNear(r, 1) || !ternNear(s, 0) || !ternNear(p, 0) || !ternNear(c, 1) {
		t.Errorf("wild dark alphas = %v %v %v %v", r, s, p, c)
	}
	if r, s, _, _ := glassSurfaceAlphas(wild, false); !ternNear(r, 1) || !ternNear(s, 0.5) {
		t.Errorf("wild light alphas = %v %v", r, s)
	}
}

func ternNear(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }

func TestTernGlassSettingsDefaults(t *testing.T) {
	want := map[string]any{
		glassKeyMaterial:    "solid",
		glassKeyOpacity:     float64(glassDefaultOpacity),
		glassKeyPaneOpacity: float64(glassDefaultPaneOpacity),
		glassKeyBlur:        float64(glassDefaultBlur),
		glassKeyFrost:       float64(glassDefaultFrost),
	}
	for k, v := range want {
		got, ok := settingsDefaults[k]
		if !ok || !reflect.DeepEqual(got, v) {
			t.Errorf("settingsDefaults[%q] = %v (%v), want %v", k, got, ok, v)
		}
	}
	if glassDefaults.Material != WindowMaterialSolid || glassDefaults.Opacity != 0.72 || glassDefaults.PaneOpacity != 0.82 || glassDefaults.Blur != 48 || glassDefaults.Frost != 0.5 {
		t.Errorf("glassDefaults = %+v", glassDefaults)
	}
}

func TestTernGlassFallbacks(t *testing.T) {
	a := New()
	if got := a.effectiveWindowMaterial(WindowMaterialGlass); got != WindowMaterialGlass {
		t.Fatalf("default effective = %q, want glass", got)
	}
	// Reduce Transparency keeps opaque surfaces.
	a.glassReduceTransparency = true
	if got := a.effectiveWindowMaterial(WindowMaterialGlass); got != WindowMaterialSolid {
		t.Errorf("reduce transparency = %q, want solid", got)
	}
	if got := a.effectiveWindowMaterial(WindowMaterialClear); got != WindowMaterialSolid {
		t.Errorf("reduce transparency clear = %q, want solid", got)
	}
	a.glassReduceTransparency = false
	// Retro themes keep opaque surfaces.
	old := w3Cur
	w3Cur.sk = &w3Skin{}
	defer func() { w3Cur = old }()
	if got := a.effectiveWindowMaterial(WindowMaterialGlass); got != WindowMaterialSolid {
		t.Errorf("retro = %q, want solid", got)
	}
}

func TestTernGlassPalette(t *testing.T) {
	a := New()
	raw := paletteDark
	a.settingsTree = map[string]any{"ui": map[string]any{"windowMaterial": "solid"}}
	if got := a.glassPalette(raw); got != raw {
		t.Fatal("solid material must keep the palette as is")
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"windowMaterial": "clear", "paneOpacity": float64(60), "windowOpacity": float64(50)}}
	cfg := a.windowAppearance()
	_, sidebarA, paneA, _ := glassSurfaceAlphas(cfg, true)
	q := a.glassPalette(raw)
	if q == raw {
		t.Fatal("glass material must return a palette copy")
	}
	if !ternNear(float32(q.Background.A)/255, paneA) {
		t.Errorf("pane alpha = %d, want ~%v", q.Background.A, paneA)
	}
	if !ternNear(float32(q.Sidebar.A)/255, sidebarA) {
		t.Errorf("sidebar alpha = %d, want ~%v", q.Sidebar.A, sidebarA)
	}
	// Text, icons and code ink stay opaque.
	if q.Foreground != raw.Foreground || q.CardForeground != raw.CardForeground || q.MutedForeground != raw.MutedForeground {
		t.Error("text colors must stay untouched")
	}
	if q.Foreground.A != 255 {
		t.Errorf("foreground alpha = %d, want 255", q.Foreground.A)
	}
	// The original palette is not mutated.
	if raw.Background != paletteDark.Background {
		t.Error("original palette mutated")
	}
}

func TestTernGlassSync(t *testing.T) {
	oldSet := glassSetWindow
	defer func() { glassSetWindow = oldSet }()
	type call struct {
		vib  mygo.Vibrancy
		blur int
	}
	calls := map[*mygo.Window]call{}
	glassSetWindow = func(w *mygo.Window, vib mygo.Vibrancy, blur int) { calls[w] = call{vib, blur} }

	a := New()
	mainW, swW, kidW := &mygo.Window{}, &mygo.Window{}, &mygo.Window{}
	a.win = mainW
	a.sw.win = swW
	kid := New()
	kid.win = kidW
	a.nw.kids = map[*App]bool{kid: true}
	old := w3Cur
	w3Cur = w3State{}
	defer func() { w3Cur = old }()

	a.settingsTree = map[string]any{"ui": map[string]any{
		"windowMaterial": "glass", "windowBlur": float64(60),
	}}
	a.syncWindowAppearance()
	cfg := a.windowAppearance()
	wantBlur := windowMaterialBlur(cfg, WindowMaterialGlass)
	wantVib := windowMaterialVibrancy(WindowMaterialGlass, VbMainVibrancy())
	if got := calls[mainW]; got != (call{wantVib, wantBlur}) {
		t.Errorf("main window = %+v, want %+v", got, call{wantVib, wantBlur})
	}
	if got := calls[swW]; got != (call{windowMaterialVibrancy(WindowMaterialGlass, mygo.VibrancyNone), wantBlur}) {
		t.Errorf("settings window = %+v", got)
	}
	if got := calls[kidW]; got != (call{wantVib, wantBlur}) {
		t.Errorf("child window = %+v", got)
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if wantVib != mygo.VibrancyGlass {
			t.Errorf("glass vibrancy = %q, want glass", wantVib)
		}
	}
	if runtime.GOOS == "darwin" && wantBlur != 60 {
		t.Errorf("darwin blur = %d, want 60", wantBlur)
	}
	if runtime.GOOS == "linux" && wantBlur != 0 {
		t.Errorf("linux blur = %d, want 0", wantBlur)
	}

	// Unchanged appearance is a no-op.
	clear(calls)
	a.syncWindowAppearance()
	if len(calls) != 0 {
		t.Fatalf("unchanged appearance reapplied: %v", calls)
	}

	// Clear material: no vibrancy, only the background blur.
	a.settingsTree = map[string]any{"ui": map[string]any{
		"windowMaterial": "clear", "windowBlur": float64(30),
	}}
	a.syncWindowAppearance()
	cfg = a.windowAppearance()
	wantBlur = windowMaterialBlur(cfg, WindowMaterialClear)
	if got := calls[mainW]; got != (call{windowMaterialVibrancy(WindowMaterialClear, VbMainVibrancy()), wantBlur}) {
		t.Errorf("clear main window = %+v", got)
	}
	if got := calls[swW]; got != (call{windowMaterialVibrancy(WindowMaterialClear, mygo.VibrancyNone), wantBlur}) {
		t.Errorf("clear settings window = %+v", got)
	}

	// Solid returns to the platform's base and no blur.
	a.settingsTree = map[string]any{"ui": map[string]any{"windowMaterial": "solid"}}
	a.syncWindowAppearance()
	if got := calls[mainW]; got != (call{VbMainVibrancy(), 0}) {
		t.Errorf("solid main window = %+v, want base %q and 0 blur", got, VbMainVibrancy())
	}
	if got := calls[swW]; got != (call{mygo.VibrancyNone, 0}) {
		t.Errorf("solid settings window = %+v", got)
	}

	// Reduce Transparency falls back to solid.
	a.settingsTree = map[string]any{"ui": map[string]any{"windowMaterial": "glass"}}
	a.glassReduceTransparency = true
	a.syncWindowAppearance()
	if got := calls[mainW]; got != (call{VbMainVibrancy(), 0}) {
		t.Errorf("reduce transparency main window = %+v, want solid", got)
	}
}

func TestTernGlassRender(t *testing.T) {
	glassTree := map[string]any{"ui": map[string]any{
		"windowMaterial": "clear", "windowOpacity": float64(50), "paneOpacity": float64(60),
		"windowBlur": float64(48), "glassFrost": float64(50),
	}}
	build := func(material string, vib bool, dark bool) *ui.Tester {
		a, _ := liveApp()
		a.settingsTree = map[string]any{"ui": map[string]any{
			"windowMaterial": material, "windowOpacity": float64(50), "paneOpacity": float64(60),
			"windowBlur": float64(48), "glassFrost": float64(50),
		}}
		a.handleEvent(ev("message_added", mustMsg("u1", "user", "hello glass", 0)))
		a.handleEvent(ev("message_added", mustMsg("a1", "assistant", "answer", 1)))
		tt := ui.NewTester(a.View, 1200, 800)
		tt.SetDark(dark)
		tt.SetVibrancy(vib)
		// Let entry animations settle so text is drawn at full opacity.
		for range 4 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		return tt
	}
	_ = glassTree

	// Solid: the root and panes keep opaque fills.
	solid := build("solid", false, false)
	img := solid.Image()
	if img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
		t.Fatal("solid frame empty")
	}
	for y := 0; y < img.Bounds().Dy(); y += 7 {
		for x := 0; x < img.Bounds().Dx(); x += 7 {
			if a := img.Pix[img.PixOffset(x, y)+3]; a != 255 {
				t.Fatalf("solid pixel (%d,%d) alpha = %d, want opaque", x, y, a)
			}
		}
	}

	// Clear with vibrancy: the root is transparent and the pane/sidebar
	// show translucent, while text stays opaque.
	glass := build("clear", true, true)
	if !glass.HasText("hello glass") {
		t.Fatalf("user text not rendered: %v", glass.Texts())
	}
	if n := glass.SceneBackdropEffects(); n != 0 {
		t.Errorf("glass view emitted %d backdrop effects, want none over the message list", n)
	}
	gimg := glass.Image()
	translucent := 0
	for y := 0; y < gimg.Bounds().Dy(); y += 7 {
		for x := 0; x < gimg.Bounds().Dx(); x += 7 {
			a := gimg.Pix[gimg.PixOffset(x, y)+3]
			if a > 0 && a < 250 {
				translucent++
			}
		}
	}
	if translucent == 0 {
		t.Fatal("glass frame has no translucent pixels: root stayed opaque")
	}
	// The user text's glyphs keep full contrast.
	r, ok := glass.Find("hello glass")
	if !ok {
		t.Fatal("text rect not found")
	}
	maxA := uint8(0)
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if x < 0 || y < 0 || x >= gimg.Bounds().Dx() || y >= gimg.Bounds().Dy() {
				continue
			}
			if a := gimg.Pix[gimg.PixOffset(x, y)+3]; a > maxA {
				maxA = a
			}
		}
	}
	if maxA != 255 {
		t.Errorf("text max alpha = %d, want opaque 255", maxA)
	}

	// Glass material (the Liquid Glass path) is translucent too.
	liquid := build("glass", true, false)
	if !liquid.HasText("hello glass") {
		t.Fatalf("glass material text not rendered: %v", liquid.Texts())
	}
	limg := liquid.Image()
	ltrans := 0
	for y := 0; y < limg.Bounds().Dy(); y += 7 {
		for x := 0; x < limg.Bounds().Dx(); x += 7 {
			if a := limg.Pix[limg.PixOffset(x, y)+3]; a > 0 && a < 250 {
				ltrans++
			}
		}
	}
	if ltrans == 0 {
		t.Fatal("liquid glass frame has no translucent pixels: root stayed opaque")
	}
}
