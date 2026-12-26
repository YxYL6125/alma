package app

// Tern chart fences: a small JSON/YAML chart description drawn natively
// with MyGo's scales and Painter, with hover tooltips, legends and a
// source toggle.

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

type ternChartSeries struct {
	Label  string
	Values []float64
	Titles []string
	Token  string
}

type ternChartMark struct {
	Value float64
	Title string
}

type ternChartPoint struct {
	ID, Label, Group, Token string
	X, Y                    float64
}

type ternChartSpec struct {
	Kind, Title, Unit, Caption, Summary, Total, Frontier string
	Pie                                                  bool
	Labels                                               []string
	Series                                               []ternChartSeries
	Marks                                                []ternChartMark
	Min, Max                                             float64
	HasMin, HasMax, Stacked, YLog, XLog, Last            bool
	Rows, Cols                                           []string
	Cells                                                [][]float64
	Points                                               []ternChartPoint
}

type ternChartState struct {
	fig  ternFigureState
	data bool
}

func ternParseChart(src string) (*ternChartSpec, bool) {
	v, ok := ternParseChartData(src)
	if !ok {
		return nil, false
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	s := &ternChartSpec{Last: true}
	s.Title = ternStr(root["title"])
	s.Unit = ternStr(root["unit"])
	s.Caption = ternStr(root["caption"])
	s.Summary = ternStr(root["summary"])
	s.Total = ternStr(root["total"])
	s.Frontier = strings.ToLower(strings.TrimSpace(ternStr(root["frontier"])))
	s.Labels = ternStringList(root["labels"])
	s.Marks = ternParseChartMarks(root["marks"])
	if n, ok := ternNum(root["min"]); ok {
		s.Min, s.HasMin = n, true
	}
	if n, ok := ternNum(root["max"]); ok {
		s.Max, s.HasMax = n, true
	}
	s.Stacked = ternBool(root["stacked"])
	s.YLog = ternBool(root["yLog"]) || ternBool(root["ylog"])
	s.XLog = ternBool(root["xLog"]) || ternBool(root["xlog"])
	if b, ok := ternBoolOK(root["last"]); ok {
		s.Last = b
	}
	rawKind := strings.ToLower(strings.TrimSpace(ternStr(root["kind"])))
	switch rawKind {
	case "", "bar", "bars":
		s.Kind = "bars"
	case "line":
		s.Kind = "line"
	case "area":
		s.Kind = "area"
	case "donut", "pie":
		s.Kind, s.Pie = "donut", rawKind == "pie"
	case "spark", "sparkline":
		s.Kind = "spark"
	case "heatmap":
		s.Kind = "heatmap"
	case "scatter":
		s.Kind = "scatter"
	default:
		return nil, false
	}
	if rawKind == "" {
		switch {
		case root["points"] != nil:
			s.Kind = "scatter"
		case root["cells"] != nil:
			s.Kind = "heatmap"
		default:
			s.Kind = "bars"
		}
	}
	switch s.Kind {
	case "bars", "line", "area", "spark", "donut":
		series, ok := ternParseChartSeries(root, s.Labels)
		if !ok {
			return nil, false
		}
		s.Series = series
		n := 0
		for _, se := range series {
			n = max(n, len(se.Values))
		}
		if len(s.Labels) == 0 && len(series) == 1 && len(series[0].Titles) > 0 {
			s.Labels = append([]string(nil), series[0].Titles...)
		}
		for len(s.Labels) < n {
			s.Labels = append(s.Labels, strconv.Itoa(len(s.Labels)))
		}
	case "heatmap":
		rows, cols, cells, ok := ternParseHeatmap(root, s.Labels)
		if !ok {
			return nil, false
		}
		s.Rows, s.Cols, s.Cells = rows, cols, cells
	case "scatter":
		points, ok := ternParseScatter(root)
		if !ok {
			return nil, false
		}
		s.Points = points
	}
	if !ternChartLogSupported(s) {
		return nil, false
	}
	return s, true
}

func ternParseChartSeries(root map[string]any, labels []string) ([]ternChartSeries, bool) {
	raw := root["series"]
	if raw == nil {
		raw = root["values"]
	}
	if raw == nil {
		raw = root["data"]
	}
	if raw == nil {
		return nil, false
	}
	if m, ok := raw.(map[string]any); ok {
		if vals := ternNumberList(m["values"]); len(vals) > 0 {
			return []ternChartSeries{{Label: ternStr(m["label"]), Values: vals, Token: ternStr(m["token"])}}, true
		}
		if n, ok := ternNum(m["value"]); ok {
			return []ternChartSeries{{Values: []float64{n}, Titles: []string{ternStr(m["label"])}, Token: ternStr(m["token"])}}, true
		}
		return nil, false
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, false
	}
	if m, ok := items[0].(map[string]any); ok {
		if _, multi := m["values"]; multi || m["data"] != nil {
			var out []ternChartSeries
			for _, it := range items {
				mm, _ := it.(map[string]any)
				if mm == nil {
					continue
				}
				vals := ternNumberList(mm["values"])
				if vals == nil {
					vals = ternNumberList(mm["data"])
				}
				if len(vals) == 0 {
					continue
				}
				out = append(out, ternChartSeries{
					Label: ternStr(mm["label"]), Values: vals,
					Titles: ternStringList(mm["titles"]), Token: ternStr(mm["token"]),
				})
			}
			if len(out) == 0 {
				return nil, false
			}
			return out, true
		}
		se := ternChartSeries{}
		for i, it := range items {
			mm, _ := it.(map[string]any)
			if mm == nil {
				continue
			}
			v, ok := ternNum(mm["value"])
			if !ok {
				continue
			}
			se.Values = append(se.Values, v)
			lab := ternStr(mm["label"])
			if lab == "" && i < len(labels) {
				lab = labels[i]
			}
			se.Titles = append(se.Titles, lab)
			if se.Label == "" {
				se.Label, se.Token = ternStr(mm["series"]), ternStr(mm["token"])
			}
		}
		if len(se.Values) == 0 {
			return nil, false
		}
		return []ternChartSeries{se}, true
	}
	vals := ternNumberList(raw)
	if len(vals) == 0 {
		return nil, false
	}
	return []ternChartSeries{{Values: vals}}, true
}

func ternParseChartMarks(v any) []ternChartMark {
	items := ternSlice(v)
	if len(items) == 0 {
		return nil
	}
	var out []ternChartMark
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if n, ok := ternNum(m["value"]); ok {
				out = append(out, ternChartMark{Value: n, Title: ternStr(m["title"])})
			}
			continue
		}
		if n, ok := ternNum(it); ok {
			out = append(out, ternChartMark{Value: n})
		}
	}
	return out
}

func ternParseHeatmap(root map[string]any, labels []string) ([]string, []string, [][]float64, bool) {
	raw := root["cells"]
	if raw == nil {
		raw = root["values"]
	}
	rowsAny := ternSlice(raw)
	var cells [][]float64
	for _, r := range rowsAny {
		if vals := ternNumberList(r); len(vals) > 0 {
			cells = append(cells, vals)
		}
	}
	if len(cells) == 0 {
		if vals := ternNumberList(raw); len(vals) > 0 {
			cells = [][]float64{vals}
		}
	}
	if len(cells) == 0 || len(cells) > 100 {
		return nil, nil, nil, false
	}
	maxCols := 0
	for _, row := range cells {
		if len(row) > 100 {
			return nil, nil, nil, false
		}
		maxCols = max(maxCols, len(row))
	}
	rows := ternStringList(root["rows"])
	for len(rows) < len(cells) {
		rows = append(rows, strconv.Itoa(len(rows)))
	}
	cols := ternStringList(root["cols"])
	if len(cols) == 0 {
		cols = append([]string(nil), labels...)
	}
	for len(cols) < maxCols {
		cols = append(cols, strconv.Itoa(len(cols)))
	}
	for i := range cells {
		for len(cells[i]) < maxCols {
			cells[i] = append(cells[i], math.NaN())
		}
	}
	return rows, cols, cells, true
}

func ternParseScatter(root map[string]any) ([]ternChartPoint, bool) {
	raw := root["points"]
	if raw == nil {
		raw = root["series"]
	}
	items := ternSlice(raw)
	var out []ternChartPoint
	var add func(v any, group, token string)
	add = func(v any, group, token string) {
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		x, okx := ternNum(m["x"])
		y, oky := ternNum(m["y"])
		if !okx || !oky {
			return
		}
		p := ternChartPoint{ID: ternStr(m["id"]), Label: ternStr(m["label"]), Group: group, Token: token, X: x, Y: y}
		if p.Group == "" {
			p.Group = ternStr(m["group"])
		}
		if p.Token == "" {
			p.Token = ternStr(m["token"])
		}
		out = append(out, p)
	}
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if pts := ternSlice(m["points"]); len(pts) > 0 {
				for _, pt := range pts {
					add(pt, ternStr(m["label"]), ternStr(m["token"]))
				}
				continue
			}
		}
		add(it, "", "")
	}
	if len(out) == 0 || len(out) > 5000 {
		return nil, false
	}
	return out, true
}

func (a *App) ternChartBlock(p *theme.Palette, fallback func(c *ui.Context, b *markdown.CodeBlockView)) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		spec, ok := ternParseChartCached(b.Code())
		if !ok {
			ternFallbackCode(c, b, fallback)
			return
		}
		box := ternFigureFrame(c, p)
		st := ui.Local(box, "tern-chart", func() ternChartState {
			return ternChartState{fig: *newTernFigureState()}
		})
		title := spec.Title
		if title == "" {
			title = "Chart · " + spec.Kind
		}
		box.Children(func() {
			head := ternFigureHeaderTagged(c, p, title, spec.Kind)
			head.Children(func() {
				view := 0
				if st.fig.source {
					view = 2
				} else if st.data {
					view = 1
				}
				if clicked := ternSegmented(c, p, []string{"Preview", "Data", "Source"}, view); clicked >= 0 && clicked != view {
					st.fig.source = clicked == 2
					st.data = clicked == 1
					c.Invalidate()
				}
				if ternCopyButton(c, p, ternCopied(c, &st.fig)) {
					ternCopyAction(c, b, &st.fig)
				}
			})
			if st.fig.source {
				ternSourceBody(c, b)
				return
			}
			h := float32(236)
			if spec.Kind == "spark" {
				h = 72
			}
			if st.data {
				ternChartDataTable(c, p, spec, max(h, 132))
			} else {
				canvas := ternFigureCanvas(c, p, "Chart: "+spec.Kind, h)
				canvas.Cursor(ui.CursorDefault)
				canvas.Draw(func(pt *ui.Painter, r ui.Rect) { ternPaintChart(pt, r, p, spec) })
			}
			if spec.Caption != "" {
				ui.Text(c, spec.Caption).FontSize(11).TextColor(p.MutedForeground).Padding(0, 12, 10, 12)
			}
		})
	}
}

// ternChartDataTable renders the chart's values as a native, keyboard-
// reachable table so values never depend on color or hover. Columns are
// user-resizable; rows are virtualized by MyGo's Table.
func ternChartDataTable(c *ui.Context, p *theme.Palette, spec *ternChartSpec, height float32) ui.Element {
	labelCol := func(title string, minW float32) ui.TableColumn {
		return ui.TableColumn{Title: title, MinWidth: minW}
	}
	numCol := func(title string) ui.TableColumn {
		return ui.TableColumn{Title: title, Width: 96, Align: ui.End}
	}
	var cols []ui.TableColumn
	var rows int
	var cell func(r, ci int) string
	switch spec.Kind {
	case "bars", "line", "area", "spark":
		cols = append(cols, labelCol("Label", 96))
		n := 0
		for si, se := range spec.Series {
			name := se.Label
			if name == "" {
				if len(spec.Series) == 1 {
					name = "Value"
				} else {
					name = "Series " + strconv.Itoa(si+1)
				}
			}
			cols = append(cols, numCol(name))
			n = max(n, len(se.Values))
		}
		rows = n
		cell = func(r, ci int) string {
			if ci == 0 {
				if r < len(spec.Labels) && spec.Labels[r] != "" {
					return spec.Labels[r]
				}
				return strconv.Itoa(r)
			}
			se := spec.Series[ci-1]
			if r >= len(se.Values) {
				return "—"
			}
			v := se.Values[r]
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return "—"
			}
			return ternChartValueLabel(v, spec.Unit, spec.YLog)
		}
	case "donut":
		slices, total := ternChartDonutSlices(spec, p)
		cols = []ui.TableColumn{labelCol("Slice", 96), numCol("Value"), numCol("Share")}
		rows = len(slices)
		cell = func(r, ci int) string {
			s := slices[r]
			switch ci {
			case 0:
				return s.label
			case 1:
				return ternFormatFloat(s.value) + spec.Unit
			default:
				if total <= 0 {
					return "—"
				}
				return ternFormatFloat(s.value/total*100) + "%"
			}
		}
	case "heatmap":
		cols = append(cols, labelCol("Row", 96))
		for _, name := range spec.Cols {
			cols = append(cols, ui.TableColumn{Title: name, Width: 72, Align: ui.End})
		}
		rows = len(spec.Cells)
		cell = func(r, ci int) string {
			if ci == 0 {
				if r < len(spec.Rows) {
					return spec.Rows[r]
				}
				return strconv.Itoa(r)
			}
			if r < len(spec.Cells) && ci-1 < len(spec.Cells[r]) {
				v := spec.Cells[r][ci-1]
				if !math.IsNaN(v) && !math.IsInf(v, 0) {
					return ternFormatFloat(v)
				}
			}
			return "—"
		}
	case "scatter":
		hasGroup := false
		for _, q := range spec.Points {
			if q.Group != "" || q.Token != "" {
				hasGroup = true
				break
			}
		}
		cols = []ui.TableColumn{labelCol("Point", 100), numCol("X"), numCol("Y")}
		if hasGroup {
			cols = append(cols, labelCol("Group", 96))
		}
		rows = len(spec.Points)
		cell = func(r, ci int) string {
			q := spec.Points[r]
			switch ci {
			case 0:
				if q.Label != "" {
					return q.Label
				}
				if q.ID != "" {
					return q.ID
				}
				return "Point " + strconv.Itoa(r+1)
			case 1:
				return ternChartValueLabel(q.X, "", spec.XLog)
			case 2:
				return ternChartValueLabel(q.Y, spec.Unit, spec.YLog)
			default:
				if q.Group != "" {
					return q.Group
				}
				return q.Token
			}
		}
	}
	if len(cols) == 0 {
		return ui.Box(c)
	}
	tbl := ui.Table(c, nil, cols, rows, func(r, ci int) {
		text := ui.Text(c, cell(r, ci)).FontSize(12).TextColor(p.Foreground).SingleLine().Ellipsis("…")
		if ci > 0 {
			text.FontFeatures("tnum")
		}
	})
	return tbl.Height(height).AlignSelf(ui.Stretch).MinWidth(0)
}

func ternPaintChart(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	pt.FollowPointer()
	switch spec.Kind {
	case "bars":
		ternPaintBars(pt, r, p, spec)
	case "line", "area":
		ternPaintLines(pt, r, p, spec)
	case "spark":
		ternPaintSpark(pt, r, p, spec)
	case "donut":
		ternPaintDonut(pt, r, p, spec)
	case "heatmap":
		ternPaintHeatmap(pt, r, p, spec)
	case "scatter":
		ternPaintScatter(pt, r, p, spec)
	}
}

func ternChartLegendItems(spec *ternChartSpec, p *theme.Palette) ([]string, []ui.Color) {
	colors := ternSeriesColors(p)
	var labels []string
	var out []ui.Color
	switch spec.Kind {
	case "bars", "line", "area":
		for i, se := range spec.Series {
			lab := se.Label
			if lab == "" {
				lab = "Series " + strconv.Itoa(i+1)
			}
			labels, out = append(labels, lab), append(out, ternSeriesAt(colors, p, i))
		}
	case "scatter":
		seen := map[string]int{}
		for _, pt := range ternChartScatterPoints(spec) {
			g := pt.Group
			if g == "" {
				g = pt.Token
			}
			if g == "" {
				continue
			}
			if _, ok := seen[g]; !ok {
				idx := len(labels)
				seen[g] = idx
				labels, out = append(labels, g), append(out, ternSeriesAt(colors, p, idx))
			}
		}
	}
	return labels, out
}

func ternPaintLegend(pt *ui.Painter, r ui.Rect, p *theme.Palette, labels []string, colors []ui.Color, kind string) {
	if len(labels) < 2 {
		return
	}
	x, y := r.X+12, r.Y+15
	for i, lab := range labels {
		tw := ternPaintTextWidth(lab, 10.5, 500)
		pw := tw + 25
		if x+pw > r.X+r.W-10 {
			break
		}
		pill := ui.Rect{X: x, Y: y - 10.5, W: pw, H: 18}
		pt.Fill(pill, p.Muted.Alpha(0.55), 5)
		col := ternSeriesAt(colors, p, i)
		kx, ky := x+7, y-1.5
		switch kind {
		case "line", "area":
			pt.Line(kx, ky, kx+8, ky, 2, col)
		case "scatter":
			pt.FillCircle(kx+4, ky, 3, col)
		default:
			pt.Fill(ui.Rect{X: kx + 0.5, Y: ky - 3.5, W: 7, H: 7}, col, 2)
		}
		ternPaintText(pt, lab, x+18, y+2, 10.5, 500, p.Foreground.Alpha(0.82), "left")
		x += pw + 6
	}
}

func ternChartPlotRect(r ui.Rect, spec *ternChartSpec, legend bool) ui.Rect {
	top, left, right, bottom := float32(10), float32(42), float32(12), float32(24)
	if legend {
		top = 28
	}
	if spec.Kind == "scatter" {
		top = 24
		if legend {
			top = 38
		}
	}
	return ui.Rect{X: r.X + left, Y: r.Y + top, W: max(20, r.W-left-right), H: max(20, r.H-top-bottom)}
}

type ternScale struct {
	log    bool
	lo, hi float64
	lin    chart.Linear
}

func (s ternScale) Valid(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return false
	}
	return !s.log || v > 0
}

func (s ternScale) At(v float64) float32 {
	if s.log {
		if !s.Valid(v) || s.hi <= s.lo {
			return 0
		}
		f := (math.Log10(v) - math.Log10(s.lo)) / (math.Log10(s.hi) - math.Log10(s.lo))
		return float32(max(0, min(1, f)))
	}
	return s.lin.At(v)
}

func (s ternScale) Ticks(n int) []chart.Tick {
	if !s.log {
		return s.lin.Ticks(n)
	}
	vals := ternLogTicks(s.lo, s.hi, n)
	out := make([]chart.Tick, len(vals))
	for i, v := range vals {
		out[i] = chart.Tick{At: s.At(v), Value: v, Label: ternLogTickLabel(v)}
	}
	return out
}

func ternLogTickLabel(v float64) string {
	if v > 0 && v < 0.01 {
		return strconv.FormatFloat(v, 'e', 2, 64)
	}
	return ternFormatFloat(v)
}

func ternChartValueLabel(v float64, unit string, log bool) string {
	if log && v > 0 && v < 0.01 {
		return strconv.FormatFloat(v, 'e', 2, 64) + unit
	}
	return ternFormatFloat(v) + unit
}

func ternLogTicks(lo, hi float64, max int) []float64 {
	if !(lo > 0 && hi > lo && !math.IsInf(hi, 0)) {
		return nil
	}
	if max < 2 {
		max = 2
	}
	a, b := int(math.Floor(math.Log10(lo))), int(math.Ceil(math.Log10(hi)))
	inside := func(v float64) bool { return v >= lo*(1-1e-9) && v <= hi*(1+1e-9) }
	var steps []float64
	for e := a; e <= b; e++ {
		for _, m := range []float64{1, 2, 5} {
			v := m * math.Pow(10, float64(e))
			if inside(v) {
				steps = append(steps, v)
			}
		}
	}
	if len(steps) < 2 {
		var out []float64
		for _, t := range chart.NewLinear(lo, hi).Nice(max).Ticks(max) {
			if t.Value > 0 && inside(t.Value) {
				out = append(out, t.Value)
			}
		}
		return out
	}
	if len(steps) <= max {
		return steps
	}
	var decades []float64
	for e := a; e <= b; e++ {
		v := math.Pow(10, float64(e))
		if inside(v) {
			decades = append(decades, v)
		}
	}
	src := steps
	if len(decades) >= 2 {
		src = decades
	}
	every := (len(src) + max - 1) / max
	out := make([]float64, 0, (len(src)+every-1)/every)
	for i := 0; i < len(src); i += every {
		out = append(out, src[i])
	}
	return out
}

func ternChartAxisScale(spec *ternChartSpec, values []float64, marks []ternChartMark, includeZero bool) (ternScale, bool) {
	all := append([]float64(nil), values...)
	for _, m := range marks {
		all = append(all, m.Value)
	}
	if spec.YLog {
		var pos []float64
		for _, v := range all {
			if v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
				pos = append(pos, v)
			}
		}
		lo, hi := 0.0, 0.0
		if len(pos) > 0 {
			lo, hi = chart.Extent(pos...)
		}
		hasMin := spec.HasMin && spec.Min > 0
		hasMax := spec.HasMax && spec.Max > 0
		if hasMin {
			lo = spec.Min
		}
		if hasMax {
			hi = spec.Max
		}
		return ternChartLogScale(lo, hi, hasMin, hasMax)
	}
	lo, hi := chart.Extent(all...)
	if includeZero && !spec.HasMin && lo > 0 {
		lo = 0
	}
	if includeZero && !spec.HasMax && hi < 0 {
		hi = 0
	}
	if spec.HasMin {
		lo = spec.Min
	}
	if spec.HasMax {
		hi = spec.Max
	}
	if hi < lo {
		return ternScale{}, false
	}
	if lo == hi {
		if !includeZero {
			lo, hi = lo-1, hi+1
		} else if lo == 0 {
			hi = 1
		} else if lo > 0 {
			lo = 0
		} else {
			hi = 0
		}
	}
	y := chart.NewLinear(lo, hi)
	if !spec.HasMin && !spec.HasMax {
		y = y.Nice(5)
	}
	return ternScale{lin: y}, true
}

func ternChartLogScale(lo, hi float64, hasMin, hasMax bool) (ternScale, bool) {
	if !(lo > 0) || !(hi > 0) {
		if lo > 0 {
			hi = lo * 10
		} else if hi > 0 {
			lo = hi / 10
		} else {
			return ternScale{}, false
		}
	}
	if lo == hi {
		if hasMin && hasMax {
			return ternScale{}, false
		}
		p := math.Pow(10, math.Floor(math.Log10(lo)))
		if p >= lo {
			p /= 10
		}
		lo, hi = p, p*10
		if !(lo > 0) {
			lo, hi = 1, 10
		}
	}
	if hi < lo {
		return ternScale{}, false
	}
	return ternScale{log: true, lo: lo, hi: hi}, true
}

func ternChartScatterPoints(spec *ternChartSpec) []ternChartPoint {
	out := make([]ternChartPoint, 0, len(spec.Points))
	for _, pt := range spec.Points {
		if spec.XLog && pt.X <= 0 || spec.YLog && pt.Y <= 0 {
			continue
		}
		if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
			continue
		}
		out = append(out, pt)
	}
	return out
}

func ternChartScatterScales(spec *ternChartSpec) (ternScale, ternScale, bool) {
	points := ternChartScatterPoints(spec)
	if len(points) == 0 {
		return ternScale{}, ternScale{}, false
	}
	xs, ys := make([]float64, 0, len(points)), make([]float64, 0, len(points))
	for _, pt := range points {
		xs, ys = append(xs, pt.X), append(ys, pt.Y)
	}
	var x ternScale
	if spec.XLog {
		lo, hi := chart.Extent(xs...)
		var ok bool
		x, ok = ternChartLogScale(lo, hi, false, false)
		if !ok {
			return ternScale{}, ternScale{}, false
		}
	} else {
		lo, hi := chart.Extent(xs...)
		if lo == hi {
			lo, hi = lo-1, hi+1
		}
		x = ternScale{lin: chart.NewLinear(lo, hi).Nice(5)}
	}
	y, ok := ternChartAxisScale(spec, ys, nil, false)
	if !ok {
		return ternScale{}, ternScale{}, false
	}
	return x, y, true
}

func ternChartLogSupported(spec *ternChartSpec) bool {
	if !spec.YLog && !spec.XLog {
		return true
	}
	switch spec.Kind {
	case "bars", "line", "area", "spark":
		if spec.XLog {
			return false
		}
		_, ok := ternChartAxisScale(spec, ternChartValues(spec), spec.Marks, true)
		return ok
	case "scatter":
		_, _, ok := ternChartScatterScales(spec)
		return ok
	default:
		return false
	}
}

func ternChartTickLabel(label, unit string) string {
	if unit != "" && len(unit) <= 3 {
		return label + unit
	}
	return label
}

func ternChartDrawYAxis(pt *ui.Painter, p *theme.Palette, spec *ternChartSpec, y ternScale, plot ui.Rect) {
	for _, tick := range y.Ticks(5) {
		yp := plot.Y + (1-tick.At)*plot.H
		pt.Line(plot.X, yp, plot.X+plot.W, yp, 1, p.Border.Alpha(0.65))
		ternPaintText(pt, ternChartTickLabel(tick.Label, spec.Unit), plot.X-6, yp+3.5, 10, 400, p.MutedForeground, "right")
	}
}

func ternChartXLabels(pt *ui.Painter, p *theme.Palette, labels []string, plot ui.Rect, at func(int) float32) {
	if len(labels) == 0 {
		return
	}
	step := max(1, (len(labels)+7)/8)
	for i, lab := range labels {
		if i%step != 0 {
			continue
		}
		x := plot.X + at(i)*plot.W
		ternPaintText(pt, lab, x, plot.Y+plot.H+16, 10, 400, p.MutedForeground, "center")
	}
}

type ternTipRow struct {
	Label string
	Value string
	Col   ui.Color
	Key   byte // 0 none, 'l' line, 's' square, 'd' dot
}

// ternChartTooltip shows the category as a quiet title and each value as
// the leading strong element, with its series label as secondary text.
func ternChartTooltip(pt *ui.Painter, p *theme.Palette, r ui.Rect, x, y float32, title string, rows []ternTipRow) {
	if title == "" && len(rows) == 0 {
		return
	}
	w := ternPaintTextWidth(title, 10.5, 500)
	for _, row := range rows {
		rw := float32(0)
		if row.Key != 0 {
			rw += 13
		}
		rw += ternPaintTextWidth(row.Value, 11.5, 600)
		if row.Label != "" {
			rw += 6 + ternPaintTextWidth(row.Label, 11, 400)
		}
		w = max(w, rw)
	}
	w += 16
	titleH := float32(0)
	if title != "" {
		titleH = 16
	}
	h := 12 + titleH + float32(len(rows))*16
	bx := min(max(x+12, r.X+4), max(r.X+4, r.X+r.W-w-4))
	by := min(max(y-h-8, r.Y+4), max(r.Y+4, r.Y+r.H-h-4))
	pt.Fill(ui.Rect{X: bx, Y: by, W: w, H: h}, p.Popover, 6)
	pt.Stroke(ui.Rect{X: bx, Y: by, W: w, H: h}, p.Border, 6, 1)
	if title != "" {
		ternPaintText(pt, title, bx+8, by+15, 10.5, 500, p.MutedForeground, "left")
	}
	rowY := by + 6 + titleH + 11
	for _, row := range rows {
		k := bx + 8
		switch row.Key {
		case 'l':
			pt.Line(k, rowY-3.5, k+8, rowY-3.5, 2, row.Col)
		case 's':
			pt.Fill(ui.Rect{X: k, Y: rowY - 7, W: 7, H: 7}, row.Col, 2)
		case 'd':
			pt.FillCircle(k+3.5, rowY-3.5, 3, row.Col)
		}
		vx := bx + 8
		if row.Key != 0 {
			vx += 13
		}
		vw := ternPaintTextWidth(row.Value, 11.5, 600)
		ternPaintText(pt, row.Value, vx, rowY, 11.5, 600, p.PopoverForeground, "left")
		if row.Label != "" {
			ternPaintText(pt, row.Label, vx+vw+6, rowY, 11, 400, p.MutedForeground, "left")
		}
		rowY += 16
	}
}

func ternPaintDashedLine(pt *ui.Painter, x0, y0, x1, y1, width, dash, gap float32, col ui.Color) {
	dx, dy := x1-x0, y1-y0
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length <= 0 {
		return
	}
	ux, uy := dx/length, dy/length
	for d := float32(0); d < length; d += dash + gap {
		e := min(d+dash, length)
		pt.Line(x0+ux*d, y0+uy*d, x0+ux*e, y0+uy*e, width, col)
	}
}

// ternPaintChartMarks draws reference marks as a dashed secondary-ink
// line labelled at the right edge with its name and value.
func ternPaintChartMarks(pt *ui.Painter, p *theme.Palette, spec *ternChartSpec, y ternScale, plot ui.Rect) {
	for _, m := range spec.Marks {
		if !y.Valid(m.Value) {
			continue
		}
		mp := plot.Y + (1-y.At(m.Value))*plot.H
		ternPaintDashedLine(pt, plot.X, mp, plot.X+plot.W, mp, 1.5, 6, 4, p.MutedForeground)
		lab := ternChartValueLabel(m.Value, spec.Unit, spec.YLog)
		if m.Title != "" {
			if strings.Contains(m.Title, lab) {
				lab = m.Title
			} else {
				lab = m.Title + " " + lab
			}
		}
		ly := mp - 5
		if ly < plot.Y+10 {
			ly = mp + 13
		}
		ternPaintText(pt, lab, plot.X+plot.W-2, ly, 10, 500, p.MutedForeground, "right")
	}
}

func ternChartValues(spec *ternChartSpec) []float64 {
	var out []float64
	for _, se := range spec.Series {
		out = append(out, se.Values...)
	}
	return out
}

// ternBarRect maps a bar spanning two y fractions to its screen rect.
// ternScale.At returns fractions from the plot's bottom (0) to its top
// (1), so the higher fraction is the rect's top edge.
func ternBarRect(plot ui.Rect, x, w, f0, f1 float32) ui.Rect {
	lo, hi := min(f0, f1), max(f0, f1)
	return ui.Rect{X: x, Y: plot.Y + (1-hi)*plot.H, W: max(1, w), H: max(1, (hi-lo)*plot.H)}
}

// ternPaintBar fills a bar with its data end rounded and its baseline
// square.
func ternPaintBar(pt *ui.Painter, r ui.Rect, col ui.Color, radius float32, up bool) {
	radius = min(radius, r.W/2)
	if radius <= 0.5 || r.H <= radius+0.5 {
		pt.Fill(r, col, 0)
		return
	}
	var path ui.Path
	if up {
		path.MoveTo(r.X, r.Y+r.H).LineTo(r.X, r.Y+radius).
			QuadTo(r.X, r.Y, r.X+radius, r.Y).
			LineTo(r.X+r.W-radius, r.Y).
			QuadTo(r.X+r.W, r.Y, r.X+r.W, r.Y+radius).
			LineTo(r.X+r.W, r.Y+r.H).Close()
	} else {
		path.MoveTo(r.X, r.Y).LineTo(r.X, r.Y+r.H-radius).
			QuadTo(r.X, r.Y+r.H, r.X+radius, r.Y+r.H).
			LineTo(r.X+r.W-radius, r.Y+r.H).
			QuadTo(r.X+r.W, r.Y+r.H, r.X+r.W, r.Y+r.H-radius).
			LineTo(r.X+r.W, r.Y).Close()
	}
	pt.FillPath(&path, col)
}

func ternPaintBars(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	legendLabels, legendColors := ternChartLegendItems(spec, p)
	ternPaintLegend(pt, r, p, legendLabels, legendColors, "bars")
	plot := ternChartPlotRect(r, spec, len(legendLabels) > 1)
	vals := ternChartValues(spec)
	y, ok := ternChartAxisScale(spec, vals, spec.Marks, true)
	if !ok {
		return
	}
	ternChartDrawYAxis(pt, p, spec, y, plot)
	band := chart.NewBand(spec.Labels...).Padding(0.2, 0.1)
	ternChartXLabels(pt, p, spec.Labels, plot, band.At)
	colors := ternSeriesColors(p)
	zeroFrac := y.At(0)
	if spec.YLog {
		zeroFrac = 0
	}
	zeroY := plot.Y + (1-zeroFrac)*plot.H
	pt.Line(plot.X, zeroY, plot.X+plot.W, zeroY, 1, p.Border)
	drawBar := func(x, w float32, v float64, col ui.Color) {
		if !y.Valid(v) {
			return
		}
		ternPaintBar(pt, ternBarRect(plot, x, w, zeroFrac, y.At(v)), col, 4, v >= 0)
	}
	nSeries := len(spec.Series)
	for i := range spec.Labels {
		span := band.Band(i)
		bx := plot.X + span.Lo*plot.W
		bw := (span.Hi - span.Lo) * plot.W
		if nSeries == 1 {
			if i < len(spec.Series[0].Values) {
				drawBar(bx+bw*0.1, bw*0.8, spec.Series[0].Values[i], ternSeriesAt(colors, p, 0))
			}
			continue
		}
		if spec.Stacked {
			pos, neg := 0.0, 0.0
			for si, se := range spec.Series {
				if i >= len(se.Values) {
					continue
				}
				v := se.Values[i]
				if !y.Valid(v) || spec.YLog && v <= 0 {
					continue
				}
				base, top := pos, pos+v
				if v < 0 {
					base, top = neg, neg+v
					neg = top
				} else {
					pos = top
				}
				y0, y1 := y.At(base), y.At(top)
				if spec.YLog && base <= 0 {
					y0 = 0
				}
				seg := ternBarRect(plot, bx+bw*0.15, bw*0.7, y0, y1)
				if base != 0 && seg.H > 4 {
					seg.H -= 2
					if v < 0 {
						seg.Y += 2
					}
				}
				ternPaintBar(pt, seg, ternSeriesAt(colors, p, si), 3, v >= 0)
			}
			continue
		}
		slot := bw / float32(nSeries)
		for si, se := range spec.Series {
			if i >= len(se.Values) {
				continue
			}
			drawBar(bx+float32(si)*slot+slot*0.12, slot*0.76, se.Values[i], ternSeriesAt(colors, p, si))
		}
	}
	ternPaintChartMarks(pt, p, spec, y, plot)
	if px, py, in := pt.Pointer(); in && px >= plot.X && px <= plot.X+plot.W && py >= plot.Y && py <= plot.Y+plot.H {
		if idx, ok := band.Index((px - plot.X) / plot.W); ok && idx < len(spec.Labels) {
			span := band.Band(idx)
			pt.Fill(ui.Rect{
				X: plot.X + span.Lo*plot.W, Y: plot.Y,
				W: (span.Hi - span.Lo) * plot.W, H: plot.H,
			}, p.Foreground.Alpha(0.045), 4)
			rows := []ternTipRow{}
			for si, se := range spec.Series {
				if idx >= len(se.Values) || !y.Valid(se.Values[idx]) {
					continue
				}
				label := se.Label
				if label == "" && len(spec.Series) > 1 {
					label = "Series " + strconv.Itoa(si+1)
				}
				rows = append(rows, ternTipRow{
					Label: label,
					Value: ternChartValueLabel(se.Values[idx], spec.Unit, spec.YLog),
					Col:   ternSeriesAt(colors, p, si),
					Key:   's',
				})
			}
			ternChartTooltip(pt, p, r, px, py, spec.Labels[idx], rows)
		}
	}
}

func ternPaintLines(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	legendLabels, legendColors := ternChartLegendItems(spec, p)
	ternPaintLegend(pt, r, p, legendLabels, legendColors, spec.Kind)
	plot := ternChartPlotRect(r, spec, len(legendLabels) > 1)
	y, ok := ternChartAxisScale(spec, ternChartValues(spec), spec.Marks, true)
	if !ok {
		return
	}
	ternChartDrawYAxis(pt, p, spec, y, plot)
	n := len(spec.Labels)
	for _, se := range spec.Series {
		n = max(n, len(se.Values))
	}
	xAt := func(i int) float32 {
		if n <= 1 {
			return 0.5
		}
		return float32(i) / float32(n-1)
	}
	ternChartXLabels(pt, p, spec.Labels, plot, xAt)
	colors := ternSeriesColors(p)
	for si, se := range spec.Series {
		col := ternSeriesAt(colors, p, si)
		if spec.Kind == "area" {
			baseFrac := y.At(0)
			if spec.YLog {
				baseFrac = 0
			}
			baseY := plot.Y + (1-baseFrac)*plot.H
			var area ui.Path
			started := false
			hasArea := false
			lastX := float32(0)
			for i, v := range se.Values {
				if !y.Valid(v) {
					if started {
						area.LineTo(lastX, baseY).Close()
						started = false
					}
					continue
				}
				x, yp := plot.X+xAt(i)*plot.W, plot.Y+(1-y.At(v))*plot.H
				if !started {
					area.MoveTo(x, baseY).LineTo(x, yp)
					started = true
				} else {
					area.LineTo(x, yp)
				}
				hasArea = true
				lastX = x
			}
			if started {
				area.LineTo(lastX, baseY).Close()
			}
			if hasArea {
				pt.FillPathGradient(&area, ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{{Color: col.Alpha(0.10), At: 0}, {Color: col.Alpha(0.01), At: 1}},
				})
			}
		}
		var line ui.Path
		started := false
		hasLine := false
		for i, v := range se.Values {
			if !y.Valid(v) {
				started = false
				continue
			}
			x, yp := plot.X+xAt(i)*plot.W, plot.Y+(1-y.At(v))*plot.H
			if !started {
				line.MoveTo(x, yp)
				started = true
			} else {
				line.LineTo(x, yp)
			}
			hasLine = true
		}
		if hasLine {
			pt.StrokePath(&line, 2, col)
		}
		if len(se.Values) <= 24 {
			for i, v := range se.Values {
				if !y.Valid(v) {
					continue
				}
				mx, my := plot.X+xAt(i)*plot.W, plot.Y+(1-y.At(v))*plot.H
				pt.FillCircle(mx, my, 4.5, p.Card)
				pt.FillCircle(mx, my, 2.5, col)
			}
		}
	}
	ternPaintChartMarks(pt, p, spec, y, plot)
	if spec.Last && len(spec.Series) == 1 {
		se := spec.Series[0]
		for i := len(se.Values) - 1; i >= 0; i-- {
			if y.Valid(se.Values[i]) {
				ternPaintText(pt, ternChartValueLabel(se.Values[i], spec.Unit, spec.YLog), plot.X+plot.W-4, plot.Y+12, 11, 600, p.Foreground, "right")
				break
			}
		}
	}
	if px, py, in := pt.Pointer(); in && px >= plot.X && px <= plot.X+plot.W && py >= plot.Y && py <= plot.Y+plot.H && n > 0 {
		idx := int(math.Round(float64((px - plot.X) / plot.W * float32(max(1, n-1)))))
		idx = max(0, min(n-1, idx))
		x := plot.X + xAt(idx)*plot.W
		ternPaintDashedLine(pt, x, plot.Y, x, plot.Y+plot.H, 1, 4, 4, p.Foreground.Alpha(0.25))
		title := ""
		if idx < len(spec.Labels) {
			title = spec.Labels[idx]
		} else {
			title = strconv.Itoa(idx)
		}
		rows := []ternTipRow{}
		for si, se := range spec.Series {
			if idx >= len(se.Values) || !y.Valid(se.Values[idx]) {
				continue
			}
			yp := plot.Y + (1-y.At(se.Values[idx]))*plot.H
			col := ternSeriesAt(colors, p, si)
			pt.FillCircle(x, yp, 6, col.Alpha(0.22))
			pt.FillCircle(x, yp, 4.5, p.Card)
			pt.FillCircle(x, yp, 3, col)
			rows = append(rows, ternTipRow{
				Label: se.Label,
				Value: ternChartValueLabel(se.Values[idx], spec.Unit, spec.YLog),
				Col:   col,
				Key:   'l',
			})
		}
		ternChartTooltip(pt, p, r, px, py, title, rows)
	}
}

func ternPaintSpark(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	plot := ui.Rect{X: r.X + 8, Y: r.Y + 8, W: max(10, r.W-16), H: max(10, r.H-16)}
	if len(spec.Series) == 0 || len(spec.Series[0].Values) == 0 {
		return
	}
	vals := spec.Series[0].Values
	y, ok := ternChartAxisScale(spec, vals, nil, true)
	if !ok {
		return
	}
	colors := ternSeriesColors(p)
	col := ternSeriesAt(colors, p, 0)
	n := len(vals)
	step := plot.W / float32(n)
	barW := max(1, step*0.72)
	zeroFrac := y.At(0)
	if spec.YLog {
		zeroFrac = 0
	}
	for i, v := range vals {
		if !y.Valid(v) {
			continue
		}
		pt.Fill(ternBarRect(plot, plot.X+float32(i)*step+(step-barW)/2, barW, zeroFrac, y.At(v)), col, 2)
	}
	if px, py, in := pt.Pointer(); in && px >= plot.X && px <= plot.X+plot.W && py >= plot.Y && py <= plot.Y+plot.H {
		idx := int((px - plot.X) / max(1, step))
		if idx >= 0 && idx < n && y.Valid(vals[idx]) {
			label := ""
			if idx < len(spec.Labels) {
				label = spec.Labels[idx]
			}
			ternChartTooltip(pt, p, r, px, py, label, []ternTipRow{{
				Value: ternChartValueLabel(vals[idx], spec.Unit, spec.YLog),
				Col:   col,
				Key:   's',
			}})
		}
	}
}

type ternChartSlice struct {
	label string
	value float64
	col   ui.Color
}

func ternChartDonutSlices(spec *ternChartSpec, p *theme.Palette) ([]ternChartSlice, float64) {
	colors := ternSeriesColors(p)
	var segs []ternChartSlice
	total := 0.0
	if len(spec.Series) == 1 {
		se := spec.Series[0]
		for i, v := range se.Values {
			if math.IsNaN(v) || v < 0 {
				continue
			}
			label := ""
			if i < len(se.Titles) {
				label = se.Titles[i]
			} else if i < len(spec.Labels) {
				label = spec.Labels[i]
			} else {
				label = strconv.Itoa(i + 1)
			}
			segs = append(segs, ternChartSlice{label, v, ternSeriesAt(colors, p, i)})
			total += v
		}
	} else {
		for i, se := range spec.Series {
			v := 0.0
			if len(se.Values) > 0 && !math.IsNaN(se.Values[0]) {
				v = se.Values[0]
			}
			if v < 0 {
				v = 0
			}
			label := se.Label
			if label == "" {
				label = "Series " + strconv.Itoa(i+1)
			}
			segs = append(segs, ternChartSlice{label, v, ternSeriesAt(colors, p, i)})
			total += v
		}
	}
	return segs, total
}

func ternArcPath(cx, cy, radius, start, end float32) *ui.Path {
	path := &ui.Path{}
	steps := max(12, int(math.Ceil(math.Abs(float64(end-start))/0.06)))
	for i := 0; i <= steps; i++ {
		a := start + (end-start)*float32(i)/float32(steps)
		x := cx + radius*float32(math.Cos(float64(a)))
		y := cy + radius*float32(math.Sin(float64(a)))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return path
}

func ternPaintDonut(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	segs, total := ternChartDonutSlices(spec, p)
	wide := r.W >= 360
	cx, cy := r.X+r.W/2, r.Y+r.H*0.44
	outer := min(r.W, r.H) * 0.34
	if wide {
		cx, cy = r.X+r.W*0.30, r.Y+r.H/2
		outer = min(r.H*0.39, r.W*0.20)
	}
	inner := outer * 0.68
	if spec.Pie {
		inner = 0
	}
	if total <= 0 {
		if !spec.Pie {
			pt.StrokePath(ternArcPath(cx, cy, (outer+inner)/2, 0, 2*math.Pi), outer-inner, p.Border.Alpha(0.4))
		} else {
			pt.FillCircle(cx, cy, outer, p.Border.Alpha(0.4))
		}
		ternPaintText(pt, "0", cx, cy+5, 18, 600, p.Foreground, "center")
	} else {
		if !spec.Pie {
			pt.StrokePath(ternArcPath(cx, cy, (outer+inner)/2, 0, 2*math.Pi), outer-inner, p.Border.Alpha(0.28))
		}
		start := float32(-math.Pi / 2)
		gap := float32(0.03)
		if len(segs) == 1 {
			gap = 0
		}
		for _, s := range segs {
			sweep := float32(s.value/total) * 2 * float32(math.Pi)
			a0, a1 := start+gap/2, start+sweep-gap/2
			if a1 > a0 {
				if spec.Pie {
					path := &ui.Path{}
					path.MoveTo(cx, cy)
					steps := max(12, int(math.Ceil(math.Abs(float64(a1-a0))/0.06)))
					for i := 0; i <= steps; i++ {
						a := a0 + (a1-a0)*float32(i)/float32(steps)
						path.LineTo(cx+outer*float32(math.Cos(float64(a))), cy+outer*float32(math.Sin(float64(a))))
					}
					path.Close()
					pt.FillPath(path, s.col)
				} else {
					pt.StrokePath(ternArcPath(cx, cy, (outer+inner)/2, a0, a1), outer-inner, s.col)
				}
			}
			start += sweep
		}
		totalText := spec.Total
		if totalText == "" {
			totalText = ternFormatFloat(total)
		}
		ternPaintText(pt, totalText, cx, cy+6, 19, 600, p.Foreground, "center")
	}
	if spec.Caption != "" {
		ternPaintText(pt, spec.Caption, cx, cy+24, 10, 400, p.MutedForeground, "center")
	}
	legX, legY := r.X+r.W*0.56, r.Y+28
	if !wide {
		legX, legY = r.X+r.W*0.60, r.Y+18
	}
	for i, s := range segs {
		if i >= 10 {
			break
		}
		y := legY + float32(i)*20
		pt.Fill(ui.Rect{X: legX, Y: y - 7, W: 7.5, H: 7.5}, s.col, 2.5)
		ternPaintText(pt, s.label, legX+14, y, 11, 500, p.Foreground, "left")
		valStr := ternFormatFloat(s.value) + spec.Unit
		if total > 0 {
			pct := ternFormatFloat(s.value/total*100) + "%"
			ternPaintText(pt, pct, r.X+r.W-12, y, 10.5, 400, p.MutedForeground, "right")
			ternPaintText(pt, valStr, r.X+r.W-64, y, 11, 600, p.Foreground.Alpha(0.88), "right")
		} else {
			ternPaintText(pt, valStr, r.X+r.W-12, y, 11, 500, p.MutedForeground, "right")
		}
	}
	if px, py, in := pt.Pointer(); in && total > 0 {
		dx, dy := px-cx, py-cy
		dist := float32(math.Hypot(float64(dx), float64(dy)))
		if dist <= outer+2 && (spec.Pie || dist >= inner-2) {
			ang := float32(math.Atan2(float64(dy), float64(dx)))
			rel := ang + math.Pi/2
			for rel < 0 {
				rel += 2 * math.Pi
			}
			for rel >= 2*math.Pi {
				rel -= 2 * math.Pi
			}
			cum := float32(0)
			for _, s := range segs {
				sweep := float32(s.value/total) * 2 * math.Pi
				if rel >= cum && rel <= cum+sweep {
					pct := 0.0
					if total > 0 {
						pct = s.value / total * 100
					}
					ternChartTooltip(pt, p, r, px, py, s.label, []ternTipRow{{
						Label: ternFormatFloat(pct) + "%",
						Value: ternFormatFloat(s.value) + spec.Unit,
						Col:   s.col,
						Key:   'd',
					}})
					break
				}
				cum += sweep
			}
		}
	}
}

func ternPaintHeatmap(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	rows, cols, cells := len(spec.Rows), len(spec.Cols), spec.Cells
	if rows == 0 || cols == 0 {
		return
	}
	plot := ui.Rect{X: r.X + 74, Y: r.Y + 24, W: max(20, r.W-86), H: max(20, r.H-34)}
	var vals []float64
	for _, row := range cells {
		for _, v := range row {
			if !math.IsNaN(v) {
				vals = append(vals, v)
			}
		}
	}
	lo, hi := chart.Extent(vals...)
	colors := ternSeriesColors(p)
	base := ternSeriesAt(colors, p, 0)
	cw, ch := plot.W/float32(cols), plot.H/float32(rows)
	for ri, row := range cells {
		y := plot.Y + float32(ri)*ch
		ternPaintText(pt, spec.Rows[ri], plot.X-8, y+ch/2+3.5, 10.5, 400, p.MutedForeground, "right")
		for ci, v := range row {
			if ci >= cols || math.IsNaN(v) {
				continue
			}
			norm := float32(0)
			if hi > lo {
				norm = float32((v - lo) / (hi - lo))
			}
			level := 0
			switch {
			case norm > 0.75:
				level = 4
			case norm > 0.5:
				level = 3
			case norm > 0.25:
				level = 2
			case norm > 0:
				level = 1
			}
			col := p.Muted.Alpha(0.3)
			if level > 0 {
				col = base.Alpha(0.18 + 0.18*float32(level))
			}
			pt.Fill(ui.Rect{X: plot.X + float32(ci)*cw + 1, Y: y + 1, W: max(1, cw-2), H: max(1, ch-2)}, col, 3)
		}
	}
	step := max(1, (cols+5)/6)
	for ci, col := range spec.Cols {
		if ci%step == 0 {
			ternPaintText(pt, col, plot.X+(float32(ci)+0.5)*cw, plot.Y-7, 10, 400, p.MutedForeground, "center")
		}
	}
	if px, py, in := pt.Pointer(); in && px >= plot.X && px <= plot.X+plot.W && py >= plot.Y && py <= plot.Y+plot.H {
		ci := int((px - plot.X) / max(1, cw))
		ri := int((py - plot.Y) / max(1, ch))
		if ri >= 0 && ri < len(cells) && ci >= 0 && ci < len(cells[ri]) && !math.IsNaN(cells[ri][ci]) {
			ternChartTooltip(pt, p, r, px, py, spec.Rows[ri]+" · "+spec.Cols[ci], []ternTipRow{{
				Value: ternFormatFloat(cells[ri][ci]),
			}})
		}
	}
}

func ternPaintScatter(pt *ui.Painter, r ui.Rect, p *theme.Palette, spec *ternChartSpec) {
	legendLabels, legendColors := ternChartLegendItems(spec, p)
	ternPaintLegend(pt, r, p, legendLabels, legendColors, "scatter")
	plot := ternChartPlotRect(r, spec, len(legendLabels) > 1)
	x, y, ok := ternChartScatterScales(spec)
	if !ok {
		return
	}
	points := ternChartScatterPoints(spec)
	ternChartDrawYAxis(pt, p, spec, y, plot)
	for _, tick := range x.Ticks(5) {
		xp := plot.X + tick.At*plot.W
		pt.Line(xp, plot.Y, xp, plot.Y+plot.H, 1, p.Border.Alpha(0.55))
		ternPaintText(pt, tick.Label, xp, plot.Y+plot.H+16, 10, 400, p.MutedForeground, "center")
	}
	colors := ternSeriesColors(p)
	groups := map[string]int{}
	for _, q := range points {
		g := q.Group
		if g == "" {
			g = q.Token
		}
		if _, ok := groups[g]; !ok {
			groups[g] = len(groups)
		}
	}
	dim := make([]bool, len(points))
	if spec.Frontier != "" {
		for i, a := range points {
			for j, b := range points {
				if i == j {
					continue
				}
				better := false
				switch spec.Frontier {
				case "up-left":
					better = b.X <= a.X && b.Y >= a.Y && (b.X < a.X || b.Y > a.Y)
				case "up-right":
					better = b.X >= a.X && b.Y >= a.Y && (b.X > a.X || b.Y > a.Y)
				case "down-left":
					better = b.X <= a.X && b.Y <= a.Y && (b.X < a.X || b.Y < a.Y)
				case "down-right":
					better = b.X >= a.X && b.Y <= a.Y && (b.X > a.X || b.Y < a.Y)
				}
				if better {
					dim[i] = true
					break
				}
			}
		}
	}
	for i, q := range points {
		g := q.Group
		if g == "" {
			g = q.Token
		}
		gi := groups[g]
		col := ternSeriesAt(colors, p, gi)
		if dim[i] {
			col = col.Alpha(0.35)
		}
		qx, qy := plot.X+x.At(q.X)*plot.W, plot.Y+(1-y.At(q.Y))*plot.H
		pt.FillCircle(qx, qy, 5.5, p.Card)
		pt.FillCircle(qx, qy, 3.5, col)
	}
	if px, py, in := pt.Pointer(); in && px >= plot.X-8 && px <= plot.X+plot.W+8 && py >= plot.Y-8 && py <= plot.Y+plot.H+8 {
		best, bd := -1, float32(14)
		for i, q := range points {
			qx, qy := plot.X+x.At(q.X)*plot.W, plot.Y+(1-y.At(q.Y))*plot.H
			d := float32(math.Hypot(float64(px-qx), float64(py-qy)))
			if d < bd {
				best, bd = i, d
			}
		}
		if best >= 0 {
			q := points[best]
			label := q.Label
			if label == "" {
				label = q.ID
			}
			if label == "" {
				label = "Point"
			}
			ternChartTooltip(pt, p, r, px, py, label, []ternTipRow{
				{Label: "x", Value: ternChartValueLabel(q.X, "", spec.XLog)},
				{Label: "y", Value: ternChartValueLabel(q.Y, spec.Unit, spec.YLog)},
			})
		}
	}
}

// ---- JSON/YAML subset ----

func ternParseChartData(src string) (any, bool) {
	var v any
	if json.Unmarshal([]byte(src), &v) == nil {
		return v, true
	}
	lines, ok := ternYAMLLines(src)
	if !ok || len(lines) == 0 {
		return nil, false
	}
	i := 0
	v, ok = ternYAMLBlock(lines, &i, lines[0].indent)
	if !ok || i != len(lines) {
		return nil, false
	}
	return v, true
}

type ternYAMLLine struct {
	indent int
	text   string
}

func ternYAMLLines(src string) ([]ternYAMLLine, bool) {
	var out []ternYAMLLine
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := ternYAMLStripComment(raw)
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := 0
		for _, r := range line {
			switch r {
			case ' ':
				indent++
			case '\t':
				indent += 2
			default:
				goto done
			}
		}
	done:
		text := strings.TrimLeft(line, " \t")
		if text == "---" || text == "..." {
			continue
		}
		if strings.Contains(text, "\t") {
			return nil, false
		}
		out = append(out, ternYAMLLine{indent: indent, text: text})
	}
	return out, true
}

func ternYAMLStripComment(s string) string {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
		} else if c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

func ternYAMLBlock(lines []ternYAMLLine, idx *int, indent int) (any, bool) {
	if *idx >= len(lines) || lines[*idx].indent < indent {
		return nil, false
	}
	if lines[*idx].text == "-" || strings.HasPrefix(lines[*idx].text, "- ") {
		var out []any
		for *idx < len(lines) && lines[*idx].indent == indent && (lines[*idx].text == "-" || strings.HasPrefix(lines[*idx].text, "- ")) {
			rest := strings.TrimSpace(lines[*idx].text[1:])
			*idx++
			if rest == "" {
				if *idx < len(lines) && lines[*idx].indent > indent {
					v, ok := ternYAMLBlock(lines, idx, lines[*idx].indent)
					if !ok {
						return nil, false
					}
					out = append(out, v)
				} else {
					out = append(out, nil)
				}
				continue
			}
			if key, val, ok := ternYAMLSplitKey(rest); ok {
				m := map[string]any{}
				if val == "" {
					if *idx < len(lines) && lines[*idx].indent > indent {
						v, ok := ternYAMLBlock(lines, idx, lines[*idx].indent)
						if !ok {
							return nil, false
						}
						m[key] = v
					} else {
						m[key] = nil
					}
				} else {
					v, ok := ternYAMLValue(val)
					if !ok {
						return nil, false
					}
					m[key] = v
				}
				if *idx < len(lines) && lines[*idx].indent > indent {
					v, ok := ternYAMLBlock(lines, idx, lines[*idx].indent)
					if !ok {
						return nil, false
					}
					if mm, ok := v.(map[string]any); ok {
						for k, x := range mm {
							m[k] = x
						}
					}
				}
				out = append(out, m)
				continue
			}
			v, ok := ternYAMLValue(rest)
			if !ok {
				return nil, false
			}
			out = append(out, v)
		}
		return out, true
	}
	m := map[string]any{}
	for *idx < len(lines) && lines[*idx].indent == indent && !(lines[*idx].text == "-" || strings.HasPrefix(lines[*idx].text, "- ")) {
		key, val, ok := ternYAMLSplitKey(lines[*idx].text)
		if !ok {
			return nil, false
		}
		*idx++
		if val == "" {
			if *idx < len(lines) && lines[*idx].indent > indent {
				v, ok := ternYAMLBlock(lines, idx, lines[*idx].indent)
				if !ok {
					return nil, false
				}
				m[key] = v
			} else {
				m[key] = nil
			}
		} else {
			v, ok := ternYAMLValue(val)
			if !ok {
				return nil, false
			}
			m[key] = v
		}
	}
	return m, true
}

func ternYAMLSplitKey(s string) (string, string, bool) {
	quote := byte(0)
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ':':
			if depth == 0 && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
				key := strings.TrimSpace(s[:i])
				key = ternUnquoteYAML(key)
				if key == "" {
					return "", "", false
				}
				return key, strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func ternYAMLValue(s string) (any, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	if s[0] == '[' || s[0] == '{' {
		return ternYAMLFlow(s)
	}
	return ternYAMLScalar(s), true
}

func ternYAMLScalar(s string) any {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return ternUnquoteYAML(s)
	}
	switch strings.ToLower(s) {
	case "true":
		return true
	case "false":
		return false
	case "null", "~":
		return nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return n
	}
	return s
}

func ternUnquoteYAML(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
		if strings.Contains(s, `\"`) || strings.Contains(s, `\\`) || strings.Contains(s, `\n`) {
			s = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(s)
		}
	}
	return s
}

func ternYAMLFlow(s string) (any, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return nil, false
	}
	switch s[0] {
	case '[':
		if s[len(s)-1] != ']' {
			return nil, false
		}
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}, true
		}
		var out []any
		for _, part := range ternYAMLFlowSplit(inner, ',') {
			v, ok := ternYAMLValue(part)
			if !ok {
				return nil, false
			}
			out = append(out, v)
		}
		return out, true
	case '{':
		if s[len(s)-1] != '}' {
			return nil, false
		}
		inner := strings.TrimSpace(s[1 : len(s)-1])
		out := map[string]any{}
		if inner == "" {
			return out, true
		}
		for _, part := range ternYAMLFlowSplit(inner, ',') {
			key, val, ok := ternYAMLSplitKeyFlow(strings.TrimSpace(part))
			if !ok {
				return nil, false
			}
			v, ok := ternYAMLValue(val)
			if !ok {
				return nil, false
			}
			out[key] = v
		}
		return out, true
	}
	return nil, false
}

func ternYAMLSplitKeyFlow(s string) (string, string, bool) {
	quote := byte(0)
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ':':
			if depth == 0 {
				key := ternUnquoteYAML(strings.TrimSpace(s[:i]))
				if key == "" {
					return "", "", false
				}
				return key, strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func ternYAMLFlowSplit(s string, sep byte) []string {
	var out []string
	start, depth := 0, 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		default:
			if c == sep && depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func ternSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func ternStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return ternFormatFloat(x)
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

func ternNum(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

func ternBool(v any) bool {
	b, _ := ternBoolOK(v)
	return b
}

func ternBoolOK(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		if strings.EqualFold(x, "true") {
			return true, true
		}
		if strings.EqualFold(x, "false") {
			return false, true
		}
	}
	return false, false
}

func ternStringList(v any) []string {
	items := ternSlice(v)
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, ternStr(it))
	}
	return out
}

func ternNumberList(v any) []float64 {
	items := ternSlice(v)
	if len(items) == 0 {
		return nil
	}
	out := make([]float64, 0, len(items))
	anyNum := false
	for _, it := range items {
		if it == nil {
			out = append(out, math.NaN())
			continue
		}
		if n, ok := ternNum(it); ok {
			out = append(out, n)
			anyNum = true
		} else {
			out = append(out, math.NaN())
		}
	}
	if !anyNum {
		return nil
	}
	return out
}
