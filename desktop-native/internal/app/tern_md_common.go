package app

// Shared chrome and colors for Tern's special code fences: diff, chart,
// DOT, TikZ and 3D models. Each renderer keeps its own state on its frame
// with ui.Local, so streaming rebuilds preserve it.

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
	ternIcSource  = lucide(`<path d="m16 18 6-6-6-6"/><path d="m8 6-6 6 6 6"/>`)
	ternIcReset   = lucide(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>`)
	ternIcZoomIn  = lucide(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="11" x2="11" y1="8" y2="14"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	ternIcZoomOut = lucide(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	ternIcFile    = lucide(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`)
	ternIcCommit  = lucide(`<circle cx="12" cy="12" r="3"/><path d="M3 12h6"/><path d="M15 12h6"/>`)
	ternIcFolder  = lucide(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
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
		return ui.Hex("#3fb950")
	}
	return ui.Hex("#1a7f37")
}

func ternDanger(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#f85149")
	}
	return ui.Hex("#d1242f")
}

func ternWarning(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#d29922")
	}
	return ui.Hex("#9a6700")
}

func ternSeriesColors(p *theme.Palette) []ui.Color {
	if p.Dark {
		return []ui.Color{
			ui.Hex("#4493f8"), ui.Hex("#3fb950"), ui.Hex("#ab7df8"),
			ui.Hex("#d29922"), ui.Hex("#f85149"), ui.Hex("#39c5cf"),
			ui.Hex("#db6d28"), ui.Hex("#a371f7"),
		}
	}
	return []ui.Color{
		ui.Hex("#0969da"), ui.Hex("#1a7f37"), ui.Hex("#8250df"),
		ui.Hex("#9a6700"), ui.Hex("#d1242f"), ui.Hex("#1b7c83"),
		ui.Hex("#bc4c00"), ui.Hex("#6639ba"),
	}
}

// ternFigureFrame is Alma's native code block surface (a.codeBlock):
// CodeBlockBg, a 1px CodeBlockEdge hairline and radiusXl corners.
func ternFigureFrame(c *ui.Context, p *theme.Palette) ui.Element {
	return ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Background(p.CodeBlockBg).
		Border(1, p.CodeBlockEdge).Radius(radiusXl).Clip()
}

// ternFigureHeader is the 27px header of Alma's code block: an 11px muted
// title over a hairline, the buttons coming after it.
func ternFigureHeader(c *ui.Context, p *theme.Palette, title string) ui.Element {
	row := ui.Row(c).Height(27).PaddingStart(10).PaddingEnd(3.25).Gap(4.875).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.CodeBlockEdge)
	row.Children(func() {
		ui.Text(c, title).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
			SingleLine().Ellipsis("…").Unselectable()
		ui.Spacer(c)
	})
	return row
}

// ternHeaderButton is Alma's ghostIcon button (view.go ghostIcon): a 19.5px
// square holding a muted 11.4px icon, hover bg-muted over a 120ms color
// fade, with the label kept as tooltip and accessible name. A nil icon is
// the small text toggle (Unified/Split), styled the same.
func ternHeaderButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, active, disabled bool) bool {
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Disabled(disabled).
		AlignItems(ui.Center).Justify(ui.Center)
	if icon != nil {
		b.Size(19.5, 19.5).Radius(radiusXs)
	} else {
		b.Padding(2, 6).Radius(radiusXs).Gap(3.25)
	}
	fg := p.MutedForeground
	if active || b.Hovered() && !disabled {
		fg = p.Foreground
	}
	if active || b.Hovered() && !disabled {
		b.Background(p.Muted)
	}
	if disabled {
		b.Opacity(0.4)
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(11.4, 11.4).TextColor(fg)
			return
		}
		ui.Text(c, label).FontSize(11).TextColor(fg).Unselectable()
	})
	return b.Clicked() && !disabled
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
	return ui.Column(c).Padding(10).Children(func() { b.Body(c) })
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
