package app

// Shared Alma-native craft chrome and palette for special Markdown fences:
// diff, chart, DOT, TikZ and 3D models. Visual grammar: elevated cards with
// subtle Sonner-style depth and copy feedback pills, cmdk segmented mode
// switches, and Floating UI canvas controls. Each renderer keeps its state
// on its frame with ui.Local so streaming rebuilds preserve it.

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	ternIcCopy    = lucide(`<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	ternIcCheck   = lucide(`<path d="M20 6 9 17l-5-5"/>`)
	ternIcReset   = lucide(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>`)
	ternIcZoomIn  = lucide(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="11" x2="11" y1="8" y2="14"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	ternIcZoomOut = lucide(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	ternIcFile    = lucide(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`)
	ternIcCommit  = lucide(`<circle cx="12" cy="12" r="3"/><path d="M3 12h6"/><path d="M15 12h6"/>`)
	ternIcWire    = lucide(`<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>`)
)

type ternFigureState struct {
	zoom     float32
	panX     float32
	panY     float32
	source   bool
	copiedAt time.Time
}

func newTernFigureState() *ternFigureState { return &ternFigureState{zoom: 1} }

func ternSuccess(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#34d399")
	}
	return ui.Hex("#129e73")
}

func ternDanger(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#fb7185")
	}
	return ui.Hex("#dc4c64")
}

func ternWarning(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#f5b74f")
	}
	return ui.Hex("#d98218")
}

// ternSeriesColors is the fixed-order categorical data palette, validated
// against the light (#ffffff) and dark (#232327) card surfaces with the
// dataviz validator: every hue passes the lightness band and adjacent CVD
// separation. The light theme's lighter hues rely on the Data table view
// for values that need text contrast.
var (
	ternSeriesLight = []ui.Color{
		ui.Hex("#257de0"), ui.Hex("#f47230"), ui.Hex("#00b894"), ui.Hex("#f2a600"),
		ui.Hex("#ee7fac"), ui.Hex("#008a17"), ui.Hex("#6a4ce2"), ui.Hex("#ec4647"),
	}
	ternSeriesDark = []ui.Color{
		ui.Hex("#338ced"), ui.Hex("#e76624"), ui.Hex("#00a888"), ui.Hex("#d28e05"),
		ui.Hex("#e24d8b"), ui.Hex("#0aac23"), ui.Hex("#9887ef"), ui.Hex("#eb6263"),
	}
)

func ternSeriesColors(p *theme.Palette) []ui.Color {
	if p.Dark {
		return ternSeriesDark
	}
	return ternSeriesLight
}

// ternSeriesAt picks a series color in fixed order. Past the eight validated
// hues it uses neutral ink instead of cycling hues, so series stay distinct
// from earlier ones; labels and the Data table carry identity.
func ternSeriesAt(colors []ui.Color, p *theme.Palette, i int) ui.Color {
	if i >= 0 && i < len(colors) {
		return colors[i]
	}
	return p.MutedForeground
}

// ternFigureFrame is an elevated Alma Studio card: crisp card surface,
// 1px hairline border, 12px corners and soft Sonner-like elevation.
func ternFigureFrame(c *ui.Context, p *theme.Palette) ui.Element {
	el := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Background(p.Card).
		Border(1, p.CodeBlockEdge).Radius(radiusXl).Clip()
	if p.Dark {
		el.Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.30))
	} else {
		el.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.05))
	}
	return el
}

// ternFigureHeader is the quiet 34px cmdk-inspired bar over a figure card:
// subtle wash, crisp medium-weight title and hairline rule.
func ternFigureHeader(c *ui.Context, p *theme.Palette, title string) ui.Element {
	return ternFigureHeaderTagged(c, p, title, "")
}

// ternFigureHeaderTagged adds a quiet micro-tag pill next to the title.
func ternFigureHeaderTagged(c *ui.Context, p *theme.Palette, title, tag string) ui.Element {
	wash := p.Muted.Alpha(0.36)
	if p.Dark {
		wash = p.Muted.Alpha(0.26)
	}
	row := ui.Row(c).Height(34).MinWidth(0).PaddingStart(12).PaddingEnd(8).Gap(6).AlignItems(ui.Center).
		Background(wash).BorderWidth(0, 0, 1, 0).BorderColor(p.CodeBlockEdge)
	row.Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(500).LineHeight(1.3).TextColor(p.Foreground).
			SingleLine().Ellipsis("…").Unselectable().MinWidth(0).Shrink(1)
		if tag != "" {
			ui.Box(c).Padding(1.5, 5.5).Radius(5).Background(p.Muted.Alpha(0.85)).
				Border(1, p.CodeBlockEdge.Alpha(0.8)).Shrink(0).Children(func() {
				ui.Text(c, tag).Font(theme.FontMono).FontSize(10).FontWeight(500).
					TextColor(p.MutedForeground).FontFeatures("tnum").Unselectable()
			})
		}
		ui.Spacer(c)
	})
	return row
}

// ternSegmented is a cmdk-style segmented pill toggle inside a recessed
// track. It returns the clicked segment index, or -1.
func ternSegmented(c *ui.Context, p *theme.Palette, labels []string, active int) int {
	clicked := -1
	trackBg := p.Muted.Alpha(0.85)
	if p.Dark {
		trackBg = p.Background.Alpha(0.55)
	}
	ui.Row(c).Padding(2).Gap(2).Radius(7).Background(trackBg).
		Border(1, p.CodeBlockEdge.Alpha(0.85)).AlignItems(ui.Center).Shrink(0).Children(func() {
		for idx, label := range labels {
			i := idx
			on := i == active
			b := ui.ButtonBase(c).Label(label).Padding(2.5, 8).Radius(5.5).
				AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer)
			fg := p.MutedForeground
			if on {
				if p.Dark {
					b.Background(p.Foreground.Alpha(0.11)).Border(1, p.Foreground.Alpha(0.15))
				} else {
					b.Background(p.Card).Border(1, p.Border.Alpha(0.85)).
						Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06))
				}
				fg = p.Foreground
			} else if b.Hovered() {
				b.Background(p.Foreground.Alpha(0.05))
				fg = p.Foreground
			}
			w := 400
			if on {
				w = 500
			}
			b.Children(func() {
				ui.Text(c, label).FontSize(11).FontWeight(w).TextColor(fg).Unselectable()
			})
			if b.Clicked() {
				clicked = i
			}
		}
	})
	return clicked
}

// ternSegSwitch is the two-way form of ternSegmented. Returns
// (leftClicked, rightClicked).
func ternSegSwitch(c *ui.Context, p *theme.Palette, leftLabel, rightLabel string, rightActive bool) (bool, bool) {
	active := 0
	if rightActive {
		active = 1
	}
	switch ternSegmented(c, p, []string{leftLabel, rightLabel}, active) {
	case 0:
		return true, false
	case 1:
		return false, true
	}
	return false, false
}

// ternCopyButton is a compact icon button that morphs into a Sonner-style
// emerald micro-pill ("Copied") for 2s after copying, while keeping the
// accessible "Copy" label intact.
func ternCopyButton(c *ui.Context, p *theme.Palette, copied bool) bool {
	if copied {
		okCol := ternSuccess(p)
		b := ui.ButtonBase(c).Label("Copy").Tooltip("Copied").
			Padding(2.5, 7).Radius(6).Gap(4).AlignItems(ui.Center).Justify(ui.Center).
			Background(okCol.Alpha(0.12)).Border(1, okCol.Alpha(0.30)).Shrink(0)
		b.Children(func() {
			ui.Icon(c, ternIcCheck).Size(11, 11).TextColor(okCol)
			ui.Text(c, "Copied").FontSize(10.5).FontWeight(500).TextColor(okCol).Unselectable()
		})
		return b.Clicked()
	}
	return ternHeaderButton(c, p, ternIcCopy, "Copy", false, false)
}

// ternHeaderButton is a quiet 22px icon or compact label button with a
// smooth hover wash.
func ternHeaderButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, active, disabled bool) bool {
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Disabled(disabled).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
	if !disabled {
		b.Cursor(ui.CursorPointer)
	}
	if icon != nil {
		b.Size(22, 22).Radius(radiusSm)
	} else {
		b.Padding(2.5, 7).Radius(radiusSm).Gap(3.5)
	}
	fg := p.MutedForeground
	if active || b.Hovered() && !disabled {
		fg = p.Foreground
	}
	if active {
		b.Background(p.Muted).Border(1, p.CodeBlockEdge)
	} else if b.Hovered() && !disabled {
		b.Background(p.Muted.Alpha(0.85))
	}
	if disabled {
		b.Opacity(0.38)
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(12, 12).TextColor(fg)
			return
		}
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(fg).Unselectable()
	})
	return b.Clicked() && !disabled
}

// ternFloatingHUD builds a Floating UI-style elevated control capsule
// anchored inside an interactive canvas (zoom/reset/wireframe).
func ternFloatingHUD(c *ui.Context, p *theme.Palette) ui.Element {
	bg := p.Popover.Alpha(0.94)
	if p.Dark {
		bg = p.Popover.Alpha(0.90)
	}
	bar := ui.Row(c).Absolute().Bottom(10).Right(10).Padding(3).Gap(2).
		Radius(8).Background(bg).Border(1, p.Border).AlignItems(ui.Center)
	if p.Dark {
		bar.Shadow(0, 6, 16, -4, ui.RGBA(0, 0, 0, 0.45))
	} else {
		bar.Shadow(0, 4, 12, -2, ui.RGBA(0, 0, 0, 0.10)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	}
	return bar
}

func ternCopied(c *ui.Context, st *ternFigureState) bool {
	return !st.copiedAt.IsZero() && c.Now().Sub(st.copiedAt) < 2*time.Second
}

func ternCopyAction(c *ui.Context, b *markdown.CodeBlockView, st *ternFigureState) {
	c.WriteClipboard(strings.TrimSuffix(b.Code(), "\n"))
	st.copiedAt = c.Now()
	c.After(2 * time.Second)
}

func ternSourceBody(c *ui.Context, b *markdown.CodeBlockView) ui.Element {
	return ui.Column(c).Padding(12).Children(func() { b.Body(c) })
}

func ternFallbackCode(c *ui.Context, b *markdown.CodeBlockView, fallback func(c *ui.Context, b *markdown.CodeBlockView)) {
	if fallback != nil {
		fallback(c, b)
		return
	}
	markdown.DefaultCodeBlock(c, b)
}

func ternFigureCanvas(c *ui.Context, p *theme.Palette, label string, height float32) ui.Element {
	return ui.Box(c).AlignSelf(ui.Stretch).MinWidth(0).Height(height).Clip().
		Role(ui.RoleImage).Label(label).Cursor(ui.CursorGrab)
}

func ternPaintText(pt *ui.Painter, text string, x, y, size float32, weight int, color ui.Color, align string) {
	if text == "" {
		return
	}
	g := ui.Shape(text, ui.Font{Size: size, Weight: weight})
	if len(g) == 0 {
		return
	}
	w := g[len(g)-1].X + g[len(g)-1].Advance
	if align == "center" {
		x -= w / 2
	} else if align == "right" {
		x -= w
	}
	pt.Glyphs(g, x, y, color)
}

func ternPaintTextWidth(text string, size float32, weight int) float32 {
	if text == "" {
		return 0
	}
	g := ui.Shape(text, ui.Font{Size: size, Weight: weight})
	if len(g) == 0 {
		return 0
	}
	return g[len(g)-1].X + g[len(g)-1].Advance
}

func ternFormatFloat(v float64) string {
	if v == 0 {
		return "0"
	}
	if v > -1e12 && v < 1e12 && v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" {
		return "0"
	}
	return s
}
