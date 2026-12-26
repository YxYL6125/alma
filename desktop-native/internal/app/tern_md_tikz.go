package app

// TikZ and LaTeX fences. A practical TikZ subset is interpreted into SVG
// and rendered through ui.ParseSVG with a bounded cache; LaTeX fences
// without a picture render through the native KaTeX-metrics math block.

import (
	"fmt"
	"hash/fnv"
	"html"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const ternTikzCM = 72.27 / 2.54

type ternTikzNode struct {
	center       [2]float64
	halfW, halfH float64
}

type ternTikzSeg struct {
	op  byte // M, L, C, Z
	pts [3][2]float64
}

type ternTikzShape struct {
	segs          []ternTikzSeg
	fill, stroke  string
	fillOpacity   float64
	strokeOpacity float64
	strokeWidth   float64
	dash          string
}

type ternTikzText struct {
	x, y, size float64
	text       string
	color      string
	weight     int
}

type ternTikzDrawing struct {
	shapes     []ternTikzShape
	texts      []ternTikzText
	minX, minY float64
	maxX, maxY float64
	has        bool
}

type ternTikzStyle struct {
	draw, fill               bool
	drawColor, fillColor     string
	textColor                string
	lineWidth                float64
	dash                     string
	arrowStart, arrowEnd     bool
	fillOpacity, drawOpacity float64
	step                     float64
}

type ternTikzCtx struct {
	p       *theme.Palette
	nodes   map[string]ternTikzNode
	colors  map[string]string
	scaleX  float64
	scaleY  float64
	style   ternTikzStyle
	drawing ternTikzDrawing
	work    int
}

func ternTikzDefaultStyle() ternTikzStyle {
	return ternTikzStyle{
		drawColor: "currentColor", fillColor: "currentColor", textColor: "currentColor",
		lineWidth: 0.6, fillOpacity: 1, drawOpacity: 1, step: ternTikzCM,
	}
}

func (d *ternTikzDrawing) addPoint(x, y float64) {
	if !d.has {
		d.minX, d.maxX, d.minY, d.maxY, d.has = x, x, y, y, true
		return
	}
	d.minX, d.maxX = min(d.minX, x), max(d.maxX, x)
	d.minY, d.maxY = min(d.minY, y), max(d.maxY, y)
}

func (d *ternTikzDrawing) addShape(s ternTikzShape) {
	if len(s.segs) == 0 {
		return
	}
	for _, seg := range s.segs {
		switch seg.op {
		case 'M', 'L':
			d.addPoint(seg.pts[0][0], seg.pts[0][1])
		case 'C':
			d.addPoint(seg.pts[0][0], seg.pts[0][1])
			d.addPoint(seg.pts[1][0], seg.pts[1][1])
			d.addPoint(seg.pts[2][0], seg.pts[2][1])
		}
	}
	d.shapes = append(d.shapes, s)
}

func (d *ternTikzDrawing) addText(t ternTikzText) {
	d.addPoint(t.x-t.size*float64(utf8.RuneCountInString(t.text))*0.28, t.y-t.size*0.65)
	d.addPoint(t.x+t.size*float64(utf8.RuneCountInString(t.text))*0.28, t.y+t.size*0.75)
	d.texts = append(d.texts, t)
}

func ternTikzStripComments(src string) string {
	var b strings.Builder
	escaped := false
	inComment := false
	for _, r := range src {
		if inComment {
			if r == '\n' {
				inComment = false
				b.WriteRune(r)
			}
			continue
		}
		if r == '%' && !escaped {
			inComment = true
			continue
		}
		if r == '\\' && !escaped {
			escaped = true
		} else {
			escaped = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func ternTikzUnsupported(src string) bool {
	for _, env := range []string{"axis", "semilogxaxis", "semilogyaxis", "loglogaxis", "polaraxis", "groupplot", "tikzcd", "circuitikz"} {
		if strings.Contains(src, `\begin{`+env+`}`) {
			return true
		}
	}
	return strings.Contains(src, "pgfplots") || strings.Contains(src, "tikz-cd") || strings.Contains(src, "circuitikz")
}

func ternTikzGroup(s string, i int, open, close byte) (string, int, bool) {
	if i >= len(s) || s[i] != open {
		return "", i, false
	}
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return s[i+1 : j], j + 1, true
			}
		}
	}
	return "", i, false
}

func ternTikzPicture(src string) (body, opts string, ok bool) {
	const begin = `\begin{tikzpicture}`
	if at := strings.Index(src, begin); at >= 0 {
		i := at + len(begin)
		for i < len(src) && unicode.IsSpace(rune(src[i])) {
			i++
		}
		if i < len(src) && src[i] == '[' {
			if o, next, ok := ternTikzGroup(src, i, '[', ']'); ok {
				opts, i = o, next
			}
		}
		start := i
		depth := 0
		for i < len(src) {
			if strings.HasPrefix(src[i:], begin) {
				depth++
				i += len(begin)
				continue
			}
			if strings.HasPrefix(src[i:], `\end{tikzpicture}`) {
				if depth == 0 {
					return src[start:i], opts, true
				}
				depth--
				i += len(`\end{tikzpicture}`)
				continue
			}
			i++
		}
		return src[start:], opts, true
	}
	trimmed := strings.TrimSpace(src)
	if strings.HasPrefix(trimmed, `\tikz`) && (len(trimmed) == 5 || !unicode.IsLetter(rune(trimmed[5]))) {
		i := 5
		for i < len(trimmed) && unicode.IsSpace(rune(trimmed[i])) {
			i++
		}
		if i < len(trimmed) && trimmed[i] == '[' {
			if o, next, ok := ternTikzGroup(trimmed, i, '[', ']'); ok {
				opts, i = o, next
			}
		}
		for i < len(trimmed) && unicode.IsSpace(rune(trimmed[i])) {
			i++
		}
		if i < len(trimmed) && trimmed[i] == '{' {
			if b, _, ok := ternTikzGroup(trimmed, i, '{', '}'); ok {
				return b, opts, true
			}
		}
		return trimmed[i:], opts, true
	}
	return src, "", true
}

func ternTikzSplitTop(s string, sep byte) []string {
	var out []string
	start, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
		default:
			if s[i] == sep && depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func ternTikzExpandForeach(body string, depth int) (string, bool) {
	if depth > 12 {
		return "", false
	}
	if !strings.Contains(body, `\foreach`) {
		return body, true
	}
	var out strings.Builder
	for i := 0; i < len(body); {
		at := strings.Index(body[i:], `\foreach`)
		if at < 0 {
			out.WriteString(body[i:])
			break
		}
		at += i
		if at+len(`\foreach`) < len(body) && unicode.IsLetter(rune(body[at+len(`\foreach`)])) {
			out.WriteString(body[i : at+len(`\foreach`)])
			i = at + len(`\foreach`)
			continue
		}
		out.WriteString(body[i:at])
		j := at + len(`\foreach`)
		for j < len(body) && unicode.IsSpace(rune(body[j])) {
			j++
		}
		if j < len(body) && body[j] == '[' {
			_, next, ok := ternTikzGroup(body, j, '[', ']')
			if !ok {
				return "", false
			}
			j = next
		}
		for j < len(body) && unicode.IsSpace(rune(body[j])) {
			j++
		}
		varStart := j
		for j < len(body) && (unicode.IsLetter(rune(body[j])) || body[j] == '\\' || body[j] == '/' || body[j] == '_') {
			j++
		}
		vars := strings.Fields(body[varStart:j])
		if len(vars) != 1 || strings.Contains(vars[0], "/") {
			return "", false
		}
		for j < len(body) && unicode.IsSpace(rune(body[j])) {
			j++
		}
		if !strings.HasPrefix(body[j:], "in") {
			return "", false
		}
		j += 2
		for j < len(body) && unicode.IsSpace(rune(body[j])) {
			j++
		}
		listText, next, ok := ternTikzGroup(body, j, '{', '}')
		if !ok {
			return "", false
		}
		j = next
		for j < len(body) && unicode.IsSpace(rune(body[j])) {
			j++
		}
		var loopBody string
		if j < len(body) && body[j] == '{' {
			loopBody, next, ok = ternTikzGroup(body, j, '{', '}')
			if !ok {
				return "", false
			}
			j = next
		} else {
			start := j
			depthB := 0
			for j < len(body) {
				if body[j] == '{' || body[j] == '[' || body[j] == '(' {
					depthB++
				} else if body[j] == '}' || body[j] == ']' || body[j] == ')' {
					depthB--
				} else if body[j] == ';' && depthB == 0 {
					j++
					break
				}
				j++
			}
			loopBody = body[start:j]
		}
		items := ternTikzForeachItems(listText)
		if len(items) == 0 || len(items) > 2000 {
			return "", false
		}
		for _, item := range items {
			sub := loopBody
			sub = ternTikzSubstituteVar(sub, vars[0], item)
			expanded, ok := ternTikzExpandForeach(sub, depth+1)
			if !ok {
				return "", false
			}
			out.WriteString(expanded)
		}
		i = j
	}
	return out.String(), true
}

func ternTikzSubstituteVar(s, name, value string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], name) {
			next := i + len(name)
			if next == len(s) || !unicode.IsLetter(rune(s[next])) {
				b.WriteString(value)
				i = next
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func ternTikzForeachItems(list string) []string {
	parts := ternTikzSplitTop(list, ',')
	if len(parts) == 1 {
		if p := strings.TrimSpace(parts[0]); p != "" {
			return []string{p}
		}
		return nil
	}
	dots := -1
	for i, p := range parts {
		if strings.TrimSpace(p) == "..." {
			dots = i
			break
		}
	}
	if dots < 0 {
		var out []string
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	first, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	last, err2 := strconv.ParseFloat(strings.TrimSpace(parts[len(parts)-1]), 64)
	if err1 != nil || err2 != nil {
		return nil
	}
	step := 1.0
	if dots >= 2 {
		if second, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && second != first {
			step = second - first
		}
	}
	if step == 0 || (last-first)/step < 0 {
		step = 1
		if last < first {
			step = -1
		}
	}
	var out []string
	for v, n := first, 0; n < 2000; v, n = v+step, n+1 {
		if step > 0 && v > last+1e-9 || step < 0 && v < last-1e-9 {
			break
		}
		out = append(out, ternFormatFloat(v))
		if math.Abs(v-last) < 1e-9 {
			break
		}
	}
	return out
}

func ternTikzEval(s string) (float64, bool) {
	p := &ternExprParser{s: strings.TrimSpace(s)}
	v, ok := p.parseExpr()
	p.skip()
	return v, ok && p.i == len(p.s)
}

type ternExprParser struct {
	s string
	i int
}

func (p *ternExprParser) skip() {
	for p.i < len(p.s) && unicode.IsSpace(rune(p.s[p.i])) {
		p.i++
	}
}

func (p *ternExprParser) parseExpr() (float64, bool) {
	v, ok := p.parseTerm()
	if !ok {
		return 0, false
	}
	for {
		p.skip()
		if p.i >= len(p.s) || p.s[p.i] != '+' && p.s[p.i] != '-' {
			return v, true
		}
		op := p.s[p.i]
		p.i++
		r, ok := p.parseTerm()
		if !ok {
			return 0, false
		}
		if op == '+' {
			v += r
		} else {
			v -= r
		}
	}
}

func (p *ternExprParser) parseTerm() (float64, bool) {
	v, ok := p.parseFactor()
	if !ok {
		return 0, false
	}
	for {
		p.skip()
		if p.i >= len(p.s) || p.s[p.i] != '*' && p.s[p.i] != '/' {
			return v, true
		}
		op := p.s[p.i]
		p.i++
		r, ok := p.parseFactor()
		if !ok || op == '/' && r == 0 {
			return 0, false
		}
		if op == '*' {
			v *= r
		} else {
			v /= r
		}
	}
}

func (p *ternExprParser) parseFactor() (float64, bool) {
	p.skip()
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		neg := p.s[p.i] == '-'
		p.i++
		v, ok := p.parseFactor()
		if neg {
			v = -v
		}
		return v, ok
	}
	v, ok := p.parsePrimary()
	if !ok {
		return 0, false
	}
	p.skip()
	if p.i < len(p.s) && p.s[p.i] == '^' {
		p.i++
		r, ok := p.parseFactor()
		if !ok {
			return 0, false
		}
		return math.Pow(v, r), true
	}
	return v, true
}

func (p *ternExprParser) parsePrimary() (float64, bool) {
	p.skip()
	if p.i >= len(p.s) {
		return 0, false
	}
	if p.s[p.i] == '(' {
		p.i++
		v, ok := p.parseExpr()
		p.skip()
		if !ok || p.i >= len(p.s) || p.s[p.i] != ')' {
			return 0, false
		}
		p.i++
		return v, true
	}
	if p.s[p.i] == '\\' || unicode.IsLetter(rune(p.s[p.i])) {
		start := p.i
		if p.s[p.i] == '\\' {
			p.i++
		}
		for p.i < len(p.s) && (unicode.IsLetter(rune(p.s[p.i])) || p.s[p.i] == '_') {
			p.i++
		}
		name := strings.TrimPrefix(p.s[start:p.i], `\`)
		if name == "pi" {
			return math.Pi, true
		}
		p.skip()
		if p.i < len(p.s) && p.s[p.i] == '(' {
			p.i++
			args := []float64{}
			for {
				v, ok := p.parseExpr()
				if !ok {
					return 0, false
				}
				args = append(args, v)
				p.skip()
				if p.i < len(p.s) && p.s[p.i] == ',' {
					p.i++
					continue
				}
				break
			}
			if p.i >= len(p.s) || p.s[p.i] != ')' {
				return 0, false
			}
			p.i++
			switch name {
			case "sqrt":
				if len(args) == 1 {
					return math.Sqrt(args[0]), true
				}
			case "sin":
				if len(args) == 1 {
					return math.Sin(args[0] * math.Pi / 180), true
				}
			case "cos":
				if len(args) == 1 {
					return math.Cos(args[0] * math.Pi / 180), true
				}
			case "tan":
				if len(args) == 1 {
					return math.Tan(args[0] * math.Pi / 180), true
				}
			case "abs":
				if len(args) == 1 {
					return math.Abs(args[0]), true
				}
			case "min":
				if len(args) >= 2 {
					return math.Min(args[0], args[1]), true
				}
			case "max":
				if len(args) >= 2 {
					return math.Max(args[0], args[1]), true
				}
			}
			return 0, false
		}
		return 0, false
	}
	start := p.i
	for p.i < len(p.s) && (p.s[p.i] >= '0' && p.s[p.i] <= '9' || p.s[p.i] == '.') {
		p.i++
	}
	if p.i == start {
		return 0, false
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	return v, err == nil
}

// ternTikzLength parses a TikZ length into points. A bare number is a
// coordinate or dimension, which TikZ reads in its default unit of 1cm.
func ternTikzLength(s string) (float64, bool) { return ternTikzLengthUnit(s, ternTikzCM) }

// ternTikzLengthPt parses a stroke-width length: a bare number there stays
// in points (line width=1 is 1pt), matching TikZ's pgflinewidth.
func ternTikzLengthPt(s string) (float64, bool) { return ternTikzLengthUnit(s, 1) }

func ternTikzLengthUnit(s string, unit float64) (float64, bool) {
	s = strings.TrimSpace(s)
	for _, u := range []struct {
		suffix string
		factor float64
	}{
		{"cm", ternTikzCM}, {"mm", ternTikzCM / 10}, {"in", 72.27},
		{"pt", 1}, {"em", 10}, {"ex", 4.3},
	} {
		if strings.HasSuffix(s, u.suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			unit = u.factor
			break
		}
	}
	v, ok := ternTikzEval(s)
	return v * unit, ok
}

func ternTikzColor(spec string, aliases map[string]string) (string, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", false
	}
	if c, ok := aliases[spec]; ok {
		return c, true
	}
	if strings.HasPrefix(spec, "#") {
		if _, ok := ternHexColor(spec); ok {
			return spec, true
		}
		return "", false
	}
	parts := strings.Split(spec, "!")
	baseName := parts[0]
	if strings.HasPrefix(baseName, "black") {
		return "currentColor", true
	}
	named := map[string]string{
		"white": "#ffffff", "red": "#ff0000", "green": "#00ff00", "blue": "#0000ff",
		"cyan": "#00ffff", "magenta": "#ff00ff", "yellow": "#ffff00", "gray": "#808080",
		"grey": "#808080", "darkgray": "#404040", "lightgray": "#c0c0c0", "brown": "#804000",
		"lime": "#bfff00", "olive": "#808000", "orange": "#ff8000", "pink": "#ffbfbf",
		"purple": "#800080", "teal": "#008080", "violet": "#8000ff",
	}
	base, ok := named[strings.ToLower(baseName)]
	if !ok {
		return "", false
	}
	if len(parts) == 1 {
		return base, true
	}
	pct, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		pct = 50
	}
	t := float32(max(0, min(100, pct)) / 100)
	other := "#ffffff"
	if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
		if strings.EqualFold(strings.TrimSpace(parts[2]), "black") {
			other = "#000000"
		} else if c, ok := named[strings.ToLower(strings.TrimSpace(parts[2]))]; ok {
			other = c
		}
	}
	return ternTikzMix(base, other, t), true
}

func ternTikzMix(a, b string, t float32) string {
	ca, cb := ui.Hex(a), ui.Hex(b)
	c := ca.Mix(cb, t)
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func ternTikzParseOpts(s string) [][2]string {
	var out [][2]string
	for _, part := range ternTikzSplitTop(s, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if at := strings.IndexByte(part, '='); at >= 0 {
			out = append(out, [2]string{strings.TrimSpace(part[:at]), strings.TrimSpace(part[at+1:])})
		} else {
			out = append(out, [2]string{part, "true"})
		}
	}
	return out
}

func ternTikzApplyStyle(st *ternTikzStyle, opts string, colors map[string]string) bool {
	for _, kv := range ternTikzParseOpts(opts) {
		k, v := strings.ToLower(kv[0]), kv[1]
		switch k {
		case "draw":
			if strings.EqualFold(v, "none") {
				st.draw = false
			} else {
				st.draw = true
				if c, ok := ternTikzColor(v, colors); ok {
					st.drawColor = c
				}
			}
		case "fill":
			if strings.EqualFold(v, "none") {
				st.fill = false
			} else {
				st.fill = true
				if c, ok := ternTikzColor(v, colors); ok {
					st.fillColor = c
				}
			}
		case "text":
			if c, ok := ternTikzColor(v, colors); ok {
				st.textColor = c
			}
		case "color":
			if c, ok := ternTikzColor(v, colors); ok {
				st.drawColor, st.fillColor, st.textColor = c, c, c
			}
		case "line width":
			if n, ok := ternTikzLengthPt(v); ok {
				st.lineWidth = n
			}
		case "thin":
			st.lineWidth = 0.4
		case "semithick":
			st.lineWidth = 0.6
		case "thick":
			st.lineWidth = 0.8
		case "very thick":
			st.lineWidth = 1.2
		case "ultra thick":
			st.lineWidth = 1.6
		case "dashed", "densely dashed", "loosely dashed":
			st.dash = k
		case "dotted", "densely dotted", "loosely dotted":
			st.dash = k
		case "dash dot", "dashdotted", "dash dot dot":
			st.dash = k
		case "solid":
			st.dash = ""
		case "->", "-latex", "-stealth":
			st.arrowEnd = true
		case "<-", "latex-", "stealth-":
			st.arrowStart = true
		case "<->":
			st.arrowStart, st.arrowEnd = true, true
		case "opacity":
			if n, err := strconv.ParseFloat(v, 64); err == nil {
				st.drawOpacity, st.fillOpacity = n, n
			}
		case "draw opacity":
			if n, err := strconv.ParseFloat(v, 64); err == nil {
				st.drawOpacity = n
			}
		case "fill opacity":
			if n, err := strconv.ParseFloat(v, 64); err == nil {
				st.fillOpacity = n
			}
		case "step":
			if n, ok := ternTikzLength(v); ok {
				st.step = n
			}
		default:
			if strings.HasPrefix(k, ">=") {
				continue
			}
			if c, ok := ternTikzColor(kv[0], colors); ok {
				st.drawColor, st.fillColor, st.textColor = c, c, c
			}
		}
	}
	return true
}

func ternTikzApplyPictureOpts(ctx *ternTikzCtx, opts string) bool {
	for _, kv := range ternTikzParseOpts(opts) {
		k, v := strings.ToLower(kv[0]), kv[1]
		switch k {
		case "scale":
			if n, ok := ternTikzEval(v); ok && n != 0 {
				ctx.scaleX, ctx.scaleY = n, n
			}
		case "xscale":
			if n, ok := ternTikzEval(v); ok && n != 0 {
				ctx.scaleX = n
			}
		case "yscale":
			if n, ok := ternTikzEval(v); ok && n != 0 {
				ctx.scaleY = n
			}
		}
	}
	return ternTikzApplyStyle(&ctx.style, opts, ctx.colors)
}

func ternTikzParseCoord(ctx *ternTikzCtx, expr string, cur [2]float64, base *[2]float64) ([2]float64, bool) {
	expr = strings.TrimSpace(expr)
	relative := false
	if strings.HasPrefix(expr, "++") {
		relative, expr = true, strings.TrimSpace(expr[2:])
	} else if strings.HasPrefix(expr, "+") {
		relative, expr = true, strings.TrimSpace(expr[1:])
	}
	var pt [2]float64
	if n, ok := ctx.nodes[expr]; ok {
		pt = n.center
	} else if at := strings.LastIndexByte(expr, '.'); at > 0 && !strings.ContainsAny(expr, ",:") {
		if n, ok := ctx.nodes[strings.TrimSpace(expr[:at])]; ok {
			switch strings.ToLower(strings.TrimSpace(expr[at+1:])) {
			case "north":
				pt = [2]float64{n.center[0], n.center[1] + n.halfH}
			case "south":
				pt = [2]float64{n.center[0], n.center[1] - n.halfH}
			case "east":
				pt = [2]float64{n.center[0] + n.halfW, n.center[1]}
			case "west":
				pt = [2]float64{n.center[0] - n.halfW, n.center[1]}
			case "north east":
				pt = [2]float64{n.center[0] + n.halfW, n.center[1] + n.halfH}
			case "north west":
				pt = [2]float64{n.center[0] - n.halfW, n.center[1] + n.halfH}
			case "south east":
				pt = [2]float64{n.center[0] + n.halfW, n.center[1] - n.halfH}
			case "south west":
				pt = [2]float64{n.center[0] - n.halfW, n.center[1] - n.halfH}
			default:
				pt = n.center
			}
		} else {
			return [2]float64{}, false
		}
	} else {
		for _, op := range []string{"|-", "-|"} {
			if at := strings.Index(expr, op); at >= 0 {
				a := strings.Trim(strings.TrimSpace(expr[:at]), "()")
				b := strings.Trim(strings.TrimSpace(expr[at+2:]), "()")
				pa, ok1 := ternTikzParseCoord(ctx, a, cur, base)
				pb, ok2 := ternTikzParseCoord(ctx, b, cur, base)
				if !ok1 || !ok2 {
					return [2]float64{}, false
				}
				if op == "|-" {
					pt = [2]float64{pa[0], pb[1]}
				} else {
					pt = [2]float64{pb[0], pa[1]}
				}
				goto done
			}
		}
		if colon := strings.IndexByte(expr, ':'); colon >= 0 {
			ang, ok := ternTikzEval(expr[:colon])
			if !ok {
				return [2]float64{}, false
			}
			radText := strings.TrimSpace(expr[colon+1:])
			var rx, ry float64
			if parts := strings.SplitN(radText, " and ", 2); len(parts) == 2 {
				var ok1, ok2 bool
				rx, ok1 = ternTikzLength(parts[0])
				ry, ok2 = ternTikzLength(parts[1])
				if !ok1 || !ok2 {
					return [2]float64{}, false
				}
			} else {
				r, ok := ternTikzLength(radText)
				if !ok {
					return [2]float64{}, false
				}
				rx, ry = r, r
			}
			a := ang * math.Pi / 180
			pt = [2]float64{rx * math.Cos(a), ry * math.Sin(a)}
		} else {
			parts := ternTikzSplitTop(expr, ',')
			if len(parts) < 2 {
				return [2]float64{}, false
			}
			x, ok1 := ternTikzLength(parts[0])
			y, ok2 := ternTikzLength(parts[1])
			if !ok1 || !ok2 {
				return [2]float64{}, false
			}
			pt = [2]float64{x, y}
		}
	}
done:
	pt[0] *= ctx.scaleX
	pt[1] *= ctx.scaleY
	if relative {
		pt[0] += cur[0]
		pt[1] += cur[1]
	}
	return pt, true
}

func ternTikzCircleSegs(cx, cy, rx, ry float64) []ternTikzSeg {
	const k = 0.5522847498307936
	return []ternTikzSeg{
		{'M', [3][2]float64{{cx + rx, cy}}},
		{'C', [3][2]float64{{cx + rx, cy + ry*k}, {cx + rx*k, cy + ry}, {cx, cy + ry}}},
		{'C', [3][2]float64{{cx - rx*k, cy + ry}, {cx - rx, cy + ry*k}, {cx - rx, cy}}},
		{'C', [3][2]float64{{cx - rx, cy - ry*k}, {cx - rx*k, cy - ry}, {cx, cy - ry}}},
		{'C', [3][2]float64{{cx + rx*k, cy - ry}, {cx + rx, cy - ry*k}, {cx + rx, cy}}},
		{'Z', [3][2]float64{}},
	}
}

func ternTikzEmitPath(ctx *ternTikzCtx, segs []ternTikzSeg, st ternTikzStyle) {
	if len(segs) == 0 || !st.draw && !st.fill {
		return
	}
	drawable := false
	for _, seg := range segs {
		if seg.op == 'L' || seg.op == 'C' || seg.op == 'Z' {
			drawable = true
			break
		}
	}
	if !drawable {
		return
	}
	s := ternTikzShape{segs: segs, strokeWidth: st.lineWidth, dash: st.dash}
	if st.fill {
		s.fill, s.fillOpacity = st.fillColor, st.fillOpacity
	}
	if st.draw {
		s.stroke, s.strokeOpacity = st.drawColor, st.drawOpacity
	}
	ctx.drawing.addShape(s)
}

func ternTikzArrow(ctx *ternTikzCtx, at, dir [2]float64, st ternTikzStyle) {
	l := math.Hypot(dir[0], dir[1])
	if l < 1e-9 {
		return
	}
	ux, uy := dir[0]/l, dir[1]/l
	px, py := -uy, ux
	length := 5.5 + st.lineWidth*2
	width := length * 0.55
	base := [2]float64{at[0] - ux*length, at[1] - uy*length}
	p1 := [2]float64{base[0] + px*width/2, base[1] + py*width/2}
	p2 := [2]float64{base[0] - px*width/2, base[1] - py*width/2}
	segs := []ternTikzSeg{
		{'M', [3][2]float64{at}},
		{'L', [3][2]float64{p1}},
		{'L', [3][2]float64{p2}},
		{'Z', [3][2]float64{}},
	}
	ctx.drawing.addShape(ternTikzShape{segs: segs, fill: st.drawColor, fillOpacity: st.drawOpacity, strokeWidth: 0})
}

func ternTikzPath(ctx *ternTikzCtx, cmd, args string) bool {
	st := ctx.style
	switch cmd {
	case "draw":
		st.draw = true
	case "fill":
		st.fill = true
	case "filldraw":
		st.draw, st.fill = true, true
	case "shade", "shadedraw":
		st.fill = true
		if cmd == "shadedraw" {
			st.draw = true
		}
	case "clip", "useasboundingbox", "pattern":
		return false
	}
	if strings.HasPrefix(args, "[") {
		if opts, next, ok := ternTikzGroup(args, 0, '[', ']'); ok {
			ternTikzApplyStyle(&st, opts, ctx.colors)
			args = strings.TrimSpace(args[next:])
		}
	}
	i := 0
	cur, start := [2]float64{}, [2]float64{}
	haveCur := false
	var segs []ternTikzSeg
	var pending byte
	var ctrl1, ctrl2 [2]float64
	add := func(op byte, pts ...[2]float64) {
		var seg ternTikzSeg
		seg.op = op
		for k, pt := range pts {
			if k < 3 {
				seg.pts[k] = pt
			}
		}
		segs = append(segs, seg)
	}
	readWord := func() string {
		for i < len(args) && unicode.IsSpace(rune(args[i])) {
			i++
		}
		s := i
		for i < len(args) && unicode.IsLetter(rune(args[i])) {
			i++
		}
		return args[s:i]
	}
	for i < len(args) {
		ctx.work++
		if ctx.work > 20000 {
			return false
		}
		for i < len(args) && unicode.IsSpace(rune(args[i])) {
			i++
		}
		if i >= len(args) {
			break
		}
		if args[i] == '[' {
			if opts, next, ok := ternTikzGroup(args, i, '[', ']'); ok {
				if pending == 't' && ternTikzPathGeometryOpts(opts) {
					return false
				}
				ternTikzApplyStyle(&st, opts, ctx.colors)
				i = next
				continue
			}
			return false
		}
		rel := false
		relUpdate := false
		j := i
		if strings.HasPrefix(args[i:], "++") {
			rel, relUpdate, j = true, true, i+2
		} else if args[i] == '+' && i+1 < len(args) && args[i+1] == '(' {
			rel, j = true, i+1
		}
		if j < len(args) && args[j] == '(' {
			inner, next, ok := ternTikzGroup(args, j, '(', ')')
			if !ok {
				return false
			}
			if rel {
				inner = "+" + inner
			}
			pt, ok := ternTikzParseCoord(ctx, inner, cur, &cur)
			if !ok {
				return false
			}
			i = next
			if pending == 0 {
				cur, start, haveCur = pt, pt, true
				add('M', pt)
				continue
			}
			switch pending {
			case '-':
				add('L', pt)
				cur = pt
			case 'h':
				add('L', [2]float64{pt[0], cur[1]})
				add('L', pt)
				cur = pt
			case 'v':
				add('L', [2]float64{cur[0], pt[1]})
				add('L', pt)
				cur = pt
			case 'r':
				add('M', cur)
				add('L', [2]float64{pt[0], cur[1]})
				add('L', pt)
				add('L', [2]float64{cur[0], pt[1]})
				add('Z')
				cur = pt
			case 'c':
				add('C', ctrl1, ctrl2, pt)
				cur = pt
			case 't':
				add('L', pt)
				cur = pt
			}
			pending = 0
			if relUpdate {
				cur = pt
			}
			continue
		}
		if strings.HasPrefix(args[i:], "--") {
			if !haveCur {
				return false
			}
			i += 2
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			if strings.HasPrefix(args[i:], "cycle") {
				i += 5
				add('Z')
				cur = start
			} else {
				pending = '-'
			}
			continue
		}
		if strings.HasPrefix(args[i:], "-|") || strings.HasPrefix(args[i:], "|-") {
			if !haveCur {
				return false
			}
			if args[i] == '-' {
				pending = 'h'
			} else {
				pending = 'v'
			}
			i += 2
			continue
		}
		if strings.HasPrefix(args[i:], "..") {
			i += 2
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			if !strings.HasPrefix(args[i:], "controls") {
				return false
			}
			i += len("controls")
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			if i >= len(args) || args[i] != '(' {
				return false
			}
			c1, next, ok := ternTikzGroup(args, i, '(', ')')
			if !ok {
				return false
			}
			c1p, ok := ternTikzParseCoord(ctx, c1, cur, &cur)
			if !ok {
				return false
			}
			i = next
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			c2p := c1p
			if strings.HasPrefix(args[i:], "and") {
				i += 3
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i >= len(args) || args[i] != '(' {
					return false
				}
				c2, next, ok := ternTikzGroup(args, i, '(', ')')
				if !ok {
					return false
				}
				c2p, ok = ternTikzParseCoord(ctx, c2, cur, &cur)
				if !ok {
					return false
				}
				i = next
			}
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			if !strings.HasPrefix(args[i:], "..") {
				return false
			}
			i += 2
			ctrl1, ctrl2, pending = c1p, c2p, 'c'
			continue
		}
		if args[i] == '\\' {
			return false
		}
		if unicode.IsLetter(rune(args[i])) {
			word := readWord()
			switch strings.ToLower(word) {
			case "rectangle":
				pending = 'r'
			case "to", "edge":
				pending = 't'
			case "cycle":
				if haveCur {
					add('Z')
					cur = start
				}
			case "circle":
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				opts := ""
				if i < len(args) && args[i] == '[' {
					o, next, ok := ternTikzGroup(args, i, '[', ']')
					if !ok {
						return false
					}
					opts, i = o, next
				}
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				r := 0.0
				for _, kv := range ternTikzParseOpts(opts) {
					if strings.EqualFold(kv[0], "radius") {
						var ok bool
						r, ok = ternTikzLength(kv[1])
						if !ok {
							return false
						}
					}
				}
				if i < len(args) && args[i] == '(' {
					inner, next, ok := ternTikzGroup(args, i, '(', ')')
					if !ok {
						return false
					}
					r, ok = ternTikzLength(inner)
					if !ok {
						return false
					}
					i = next
				}
				cst := st
				ternTikzApplyStyle(&cst, opts, ctx.colors)
				if r <= 0 {
					return false
				}
				ternTikzEmitPath(ctx, ternTikzCircleSegs(cur[0], cur[1], r, r), cst)
			case "ellipse":
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				rx, ry := 0.0, 0.0
				opts := ""
				if i < len(args) && args[i] == '[' {
					o, next, ok := ternTikzGroup(args, i, '[', ']')
					if !ok {
						return false
					}
					opts = o
					for _, kv := range ternTikzParseOpts(o) {
						switch strings.ToLower(kv[0]) {
						case "x radius":
							var ok bool
							rx, ok = ternTikzLength(kv[1])
							if !ok {
								return false
							}
						case "y radius":
							var ok bool
							ry, ok = ternTikzLength(kv[1])
							if !ok {
								return false
							}
						case "radius":
							var ok bool
							rx, ok = ternTikzLength(kv[1])
							if !ok {
								return false
							}
							ry = rx
						}
					}
					i = next
				}
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i < len(args) && args[i] == '(' {
					inner, next, ok := ternTikzGroup(args, i, '(', ')')
					if !ok {
						return false
					}
					parts := strings.SplitN(inner, " and ", 2)
					rx, ok = ternTikzLength(parts[0])
					if !ok {
						return false
					}
					if len(parts) == 2 {
						ry, ok = ternTikzLength(parts[1])
						if !ok {
							return false
						}
					} else {
						ry = rx
					}
					i = next
				}
				if rx <= 0 || ry <= 0 {
					return false
				}
				cst := st
				ternTikzApplyStyle(&cst, opts, ctx.colors)
				ternTikzEmitPath(ctx, ternTikzCircleSegs(cur[0], cur[1], rx, ry), cst)
			case "arc":
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				startA, endA, rad := 0.0, 0.0, 0.0
				if i < len(args) && args[i] == '[' {
					o, next, ok := ternTikzGroup(args, i, '[', ']')
					if !ok {
						return false
					}
					for _, kv := range ternTikzParseOpts(o) {
						switch strings.ToLower(kv[0]) {
						case "start angle":
							var ok bool
							startA, ok = ternTikzEval(kv[1])
							if !ok {
								return false
							}
						case "end angle":
							var ok bool
							endA, ok = ternTikzEval(kv[1])
							if !ok {
								return false
							}
						case "radius":
							var ok bool
							rad, ok = ternTikzLength(kv[1])
							if !ok {
								return false
							}
						}
					}
					i = next
				}
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i < len(args) && args[i] == '(' {
					inner, next, ok := ternTikzGroup(args, i, '(', ')')
					if !ok {
						return false
					}
					parts := strings.Split(inner, ":")
					if len(parts) != 3 {
						return false
					}
					startA, ok = ternTikzEval(parts[0])
					if !ok {
						return false
					}
					endA, ok = ternTikzEval(parts[1])
					if !ok {
						return false
					}
					rad, ok = ternTikzLength(parts[2])
					if !ok {
						return false
					}
					i = next
				}
				if rad <= 0 || !haveCur {
					return false
				}
				sx := math.Cos(startA * math.Pi / 180)
				sy := math.Sin(startA * math.Pi / 180)
				cx, cy := cur[0]-rad*sx, cur[1]-rad*sy
				steps := max(2, int(math.Abs(endA-startA)/6))
				for k := 1; k <= steps; k++ {
					a := (startA + (endA-startA)*float64(k)/float64(steps)) * math.Pi / 180
					p := [2]float64{cx + rad*math.Cos(a), cy + rad*math.Sin(a)}
					add('L', p)
					cur = p
				}
			case "grid":
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i < len(args) && args[i] == '[' {
					o, next, ok := ternTikzGroup(args, i, '[', ']')
					if !ok {
						return false
					}
					ternTikzApplyStyle(&st, o, ctx.colors)
					i = next
				}
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i < len(args) && args[i] == '(' {
					inner, next, ok := ternTikzGroup(args, i, '(', ')')
					if !ok {
						return false
					}
					to, ok := ternTikzParseCoord(ctx, inner, cur, &cur)
					if !ok || !haveCur || st.step <= 0 {
						return false
					}
					for x := min(cur[0], to[0]); x <= max(cur[0], to[0])+1e-9; x += st.step {
						ternTikzEmitPath(ctx, []ternTikzSeg{{'M', [3][2]float64{{x, cur[1]}}}, {'L', [3][2]float64{{x, to[1]}}}}, st)
					}
					for y := min(cur[1], to[1]); y <= max(cur[1], to[1])+1e-9; y += st.step {
						ternTikzEmitPath(ctx, []ternTikzSeg{{'M', [3][2]float64{{cur[0], y}}}, {'L', [3][2]float64{{to[0], y}}}}, st)
					}
					cur = to
					i = next
				} else {
					return false
				}
			case "node":
				ternTikzNodeOnPath(ctx, args, &i, cur)
			default:
				return false
			}
			continue
		}
		i++
	}
	if pending != 0 {
		return false
	}
	ternTikzEmitPath(ctx, segs, st)
	if st.draw && (st.arrowStart || st.arrowEnd) {
		var pts [][2]float64
		for _, seg := range segs {
			switch seg.op {
			case 'M', 'L':
				pts = append(pts, seg.pts[0])
			case 'C':
				pts = append(pts, seg.pts[2])
			}
		}
		if len(pts) >= 2 {
			if st.arrowEnd {
				ternTikzArrow(ctx, pts[len(pts)-1], [2]float64{pts[len(pts)-1][0] - pts[len(pts)-2][0], pts[len(pts)-1][1] - pts[len(pts)-2][1]}, st)
			}
			if st.arrowStart {
				ternTikzArrow(ctx, pts[0], [2]float64{pts[0][0] - pts[1][0], pts[0][1] - pts[1][1]}, st)
			}
		}
	}
	return true
}

func ternTikzLabelText(s string) string {
	s = strings.TrimSpace(s)
	for _, cmd := range []string{"textbf", "textit", "textrm", "textsf", "texttt", "mathrm", "mathbf", "text"} {
		s = strings.ReplaceAll(s, `\`+cmd+`{`, "")
	}
	s = strings.ReplaceAll(s, "$", "")
	s = strings.ReplaceAll(s, "\\\\", " ")
	s = strings.NewReplacer(`\,`, " ", `\;`, " ", `\:`, " ", `\!`, "", `{`, "", `}`, "").Replace(s)
	return strings.TrimSpace(s)
}

func ternTikzNodeOpts(ctx *ternTikzCtx, opts string, st *ternTikzStyle) (shape string, minW, minH, innerSep, fontSize float64, placement, anchor string) {
	shape = "rectangle"
	innerSep = 3
	fontSize = 10
	placement = ""
	anchor = "center"
	for _, kv := range ternTikzParseOpts(opts) {
		k, v := strings.ToLower(kv[0]), kv[1]
		switch k {
		case "circle":
			shape = "circle"
		case "ellipse":
			shape = "ellipse"
		case "rectangle":
			shape = "rectangle"
		case "diamond":
			shape = "diamond"
		case "draw", "fill", "text", "color", "thick", "thin", "very thick", "dashed", "dotted", "->", "<-", "<->":
			opt := kv[0]
			if kv[1] != "true" {
				opt = kv[0] + "=" + kv[1]
			}
			ternTikzApplyStyle(st, opt, ctx.colors)
		case "minimum width":
			minW, _ = ternTikzLength(v)
		case "minimum height":
			minH, _ = ternTikzLength(v)
		case "inner sep":
			innerSep, _ = ternTikzLength(v)
		case "font":
			for _, f := range []struct {
				name string
				size float64
			}{{"tiny", 5}, {"scriptsize", 7}, {"footnotesize", 8}, {"small", 9}, {"large", 12}, {"Large", 14.4}, {"huge", 20.7}} {
				if strings.Contains(v, f.name) {
					fontSize = f.size
				}
			}
		case "above":
			placement = "above"
		case "below":
			placement = "below"
		case "left":
			placement = "left"
		case "right":
			placement = "right"
		case "above left", "above right", "below left", "below right":
			placement = k
		case "anchor":
			anchor = strings.ToLower(v)
		default:
			if c, ok := ternTikzColor(kv[0], ctx.colors); ok {
				st.drawColor, st.fillColor, st.textColor = c, c, c
			}
		}
	}
	return
}

func ternTikzPlaceNode(ctx *ternTikzCtx, name, label, opts string, at [2]float64) {
	st := ctx.style
	shape, minW, minH, innerSep, fontSize, placement, anchor := ternTikzNodeOpts(ctx, opts, &st)
	label = ternTikzLabelText(label)
	w := float64(utf8.RuneCountInString(label))*fontSize*0.56 + 2*innerSep
	h := fontSize*1.25 + 2*innerSep
	w, h = max(w, minW), max(h, minH)
	hw, hh := w/2, h/2
	switch placement {
	case "above":
		at[1] += hh + 3
	case "below":
		at[1] -= hh + 3
	case "left":
		at[0] -= hw + 3
	case "right":
		at[0] += hw + 3
	case "above left":
		at[0], at[1] = at[0]-hw-3, at[1]+hh+3
	case "above right":
		at[0], at[1] = at[0]+hw+3, at[1]+hh+3
	case "below left":
		at[0], at[1] = at[0]-hw-3, at[1]-hh-3
	case "below right":
		at[0], at[1] = at[0]+hw+3, at[1]-hh-3
	}
	switch anchor {
	case "north":
		at[1] -= hh
	case "south":
		at[1] += hh
	case "east":
		at[0] -= hw
	case "west":
		at[0] += hw
	case "north east":
		at[0], at[1] = at[0]-hw, at[1]-hh
	case "north west":
		at[0], at[1] = at[0]+hw, at[1]-hh
	case "south east":
		at[0], at[1] = at[0]-hw, at[1]+hh
	case "south west":
		at[0], at[1] = at[0]+hw, at[1]+hh
	}
	if name != "" {
		ctx.nodes[name] = ternTikzNode{center: at, halfW: hw, halfH: hh}
	}
	if st.draw || st.fill {
		var segs []ternTikzSeg
		switch shape {
		case "circle":
			r := max(hw, hh)
			segs = ternTikzCircleSegs(at[0], at[1], r, r)
		case "ellipse":
			segs = ternTikzCircleSegs(at[0], at[1], hw, hh)
		case "diamond":
			segs = []ternTikzSeg{
				{'M', [3][2]float64{{at[0], at[1] + hh}}},
				{'L', [3][2]float64{{at[0] + hw, at[1]}}},
				{'L', [3][2]float64{{at[0], at[1] - hh}}},
				{'L', [3][2]float64{{at[0] - hw, at[1]}}},
				{'Z', [3][2]float64{}},
			}
		default:
			segs = []ternTikzSeg{
				{'M', [3][2]float64{{at[0] - hw, at[1] - hh}}},
				{'L', [3][2]float64{{at[0] + hw, at[1] - hh}}},
				{'L', [3][2]float64{{at[0] + hw, at[1] + hh}}},
				{'L', [3][2]float64{{at[0] - hw, at[1] + hh}}},
				{'Z', [3][2]float64{}},
			}
		}
		ternTikzEmitPath(ctx, segs, st)
	}
	if label != "" {
		ctx.drawing.addText(ternTikzText{x: at[0], y: at[1], size: fontSize, text: label, color: st.textColor, weight: 400})
	}
}

func ternTikzNodeOnPath(ctx *ternTikzCtx, args string, i *int, cur [2]float64) {
	for *i < len(args) && unicode.IsSpace(rune(args[*i])) {
		*i++
	}
	opts := ""
	if *i < len(args) && args[*i] == '[' {
		if o, next, ok := ternTikzGroup(args, *i, '[', ']'); ok {
			opts, *i = o, next
		}
	}
	for *i < len(args) && unicode.IsSpace(rune(args[*i])) {
		*i++
	}
	label := ""
	if *i < len(args) && args[*i] == '{' {
		if b, next, ok := ternTikzGroup(args, *i, '{', '}'); ok {
			label, *i = b, next
		}
	}
	ternTikzPlaceNode(ctx, "", label, opts, cur)
}

func ternTikzNodeCommand(ctx *ternTikzCtx, args string) bool {
	name, opts, label := "", "", ""
	at := [2]float64{}
	i := 0
	for i < len(args) {
		for i < len(args) && unicode.IsSpace(rune(args[i])) {
			i++
		}
		if i >= len(args) {
			break
		}
		switch args[i] {
		case '[':
			o, next, ok := ternTikzGroup(args, i, '[', ']')
			if !ok {
				return false
			}
			opts, i = o, next
		case '(':
			inner, next, ok := ternTikzGroup(args, i, '(', ')')
			if !ok {
				return false
			}
			if name == "" {
				name = strings.TrimSpace(inner)
			} else if p, ok := ternTikzParseCoord(ctx, inner, [2]float64{}, &at); ok {
				at = p
			}
			i = next
		case '{':
			b, next, ok := ternTikzGroup(args, i, '{', '}')
			if !ok {
				return false
			}
			label, i = b, next
		default:
			if strings.HasPrefix(args[i:], "at") {
				i += 2
				for i < len(args) && unicode.IsSpace(rune(args[i])) {
					i++
				}
				if i < len(args) && args[i] == '(' {
					inner, next, ok := ternTikzGroup(args, i, '(', ')')
					if !ok {
						return false
					}
					if p, ok := ternTikzParseCoord(ctx, inner, [2]float64{}, &at); ok {
						at = p
					}
					i = next
					continue
				}
			}
			i++
		}
	}
	ternTikzPlaceNode(ctx, name, label, opts, at)
	return true
}

func ternTikzCoordinateCommand(ctx *ternTikzCtx, args string) bool {
	name, coord := "", ""
	i := 0
	for i < len(args) {
		for i < len(args) && unicode.IsSpace(rune(args[i])) {
			i++
		}
		if i >= len(args) {
			break
		}
		if args[i] == '(' && name == "" {
			inner, next, ok := ternTikzGroup(args, i, '(', ')')
			if !ok {
				return false
			}
			name, i = strings.TrimSpace(inner), next
			continue
		}
		if strings.HasPrefix(args[i:], "at") {
			i += 2
			for i < len(args) && unicode.IsSpace(rune(args[i])) {
				i++
			}
			if i < len(args) && args[i] == '(' {
				inner, next, ok := ternTikzGroup(args, i, '(', ')')
				if !ok {
					return false
				}
				coord, i = inner, next
				continue
			}
		}
		i++
	}
	if name == "" || coord == "" {
		return false
	}
	var origin [2]float64
	pt, ok := ternTikzParseCoord(ctx, coord, origin, &origin)
	if !ok {
		return false
	}
	ctx.nodes[name] = ternTikzNode{center: pt}
	return true
}

func ternTikzReadStatement(s string, i int) (string, int) {
	start := i
	depth := 0
	for i < len(s) {
		switch s[i] {
		case '\\':
			i++
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
		case ';':
			if depth == 0 {
				return strings.TrimSpace(s[start:i]), i + 1
			}
		}
		i++
	}
	return strings.TrimSpace(s[start:i]), i
}

func ternTikzSkipGroups(s string, i int) int {
	for {
		for i < len(s) && unicode.IsSpace(rune(s[i])) {
			i++
		}
		if i >= len(s) || s[i] != '{' && s[i] != '[' {
			return i
		}
		open := s[i]
		close := byte('}')
		if open == '[' {
			close = ']'
		}
		_, next, ok := ternTikzGroup(s, i, open, close)
		if !ok {
			return i
		}
		i = next
	}
}

func ternTikzScopeUnsupported(opts string) bool {
	for _, kv := range ternTikzParseOpts(opts) {
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		switch k {
		case "shift", "xshift", "yshift", "scale", "xscale", "yscale", "rotate",
			"cm", "transform", "transform canvas", "transform shape", "reset cm",
			"local bounding box", "name prefix", "name suffix":
			return true
		}
	}
	return false
}

func ternTikzPathGeometryOpts(opts string) bool {
	for _, kv := range ternTikzParseOpts(opts) {
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "bend", "bend left", "bend right", "out", "in", "looseness", "relative", "controls", "distance":
			return true
		}
	}
	return false
}

func ternTikzRun(ctx *ternTikzCtx, body string) bool {
	for i := 0; i < len(body); {
		ctx.work++
		if ctx.work > 20000 {
			return false
		}
		for i < len(body) && (unicode.IsSpace(rune(body[i])) || body[i] == '{' || body[i] == '}') {
			i++
		}
		if i >= len(body) {
			break
		}
		if body[i] != '\\' {
			i++
			continue
		}
		i++
		start := i
		for i < len(body) && unicode.IsLetter(rune(body[i])) {
			i++
		}
		name := body[start:i]
		switch name {
		case "draw", "fill", "filldraw", "path", "shade", "shadedraw", "clip", "useasboundingbox", "pattern":
			stmt, next := ternTikzReadStatement(body, i)
			if !ternTikzPath(ctx, name, stmt) {
				return false
			}
			i = next
		case "node":
			stmt, next := ternTikzReadStatement(body, i)
			if !ternTikzNodeCommand(ctx, stmt) {
				return false
			}
			i = next
		case "coordinate":
			stmt, next := ternTikzReadStatement(body, i)
			if !ternTikzCoordinateCommand(ctx, stmt) {
				return false
			}
			i = next
		case "begin", "end":
			env := ""
			for i < len(body) && unicode.IsSpace(rune(body[i])) {
				i++
			}
			if i < len(body) && body[i] == '{' {
				if inner, next, ok := ternTikzGroup(body, i, '{', '}'); ok {
					env = strings.TrimSpace(inner)
					i = next
				}
			}
			opts := ""
			for i < len(body) && unicode.IsSpace(rune(body[i])) {
				i++
			}
			if i < len(body) && body[i] == '[' {
				if inner, next, ok := ternTikzGroup(body, i, '[', ']'); ok {
					opts = inner
					i = next
				}
			}
			if name == "begin" {
				switch env {
				case "scope":
					if ternTikzScopeUnsupported(opts) {
						return false
					}
				case "pgfonlayer":
				default:
					return false
				}
			} else {
				switch env {
				case "scope", "pgfonlayer":
				default:
					return false
				}
			}
		case "colorlet", "definecolor":
			for i < len(body) && unicode.IsSpace(rune(body[i])) {
				i++
			}
			if i < len(body) && body[i] == '{' {
				if cname, next, ok := ternTikzGroup(body, i, '{', '}'); ok {
					i = next
					for i < len(body) && unicode.IsSpace(rune(body[i])) {
						i++
					}
					if i < len(body) && body[i] == '{' {
						if spec, next, ok := ternTikzGroup(body, i, '{', '}'); ok {
							i = next
							if name == "colorlet" {
								if c, ok := ternTikzColor(spec, ctx.colors); ok {
									ctx.colors[strings.TrimSpace(cname)] = c
								}
							} else {
								// definecolor{name}{model}{spec}: accept the spec as a color.
								for i < len(body) && unicode.IsSpace(rune(body[i])) {
									i++
								}
								if i < len(body) && body[i] == '{' {
									if spec2, next, ok := ternTikzGroup(body, i, '{', '}'); ok {
										i = next
										if c, ok := ternTikzColor(spec2, ctx.colors); ok {
											ctx.colors[strings.TrimSpace(cname)] = c
										}
									}
								}
							}
						}
					}
				}
			}
		case "tikz":
			for i < len(body) && unicode.IsSpace(rune(body[i])) {
				i++
			}
			if i < len(body) && body[i] == '[' {
				if o, next, ok := ternTikzGroup(body, i, '[', ']'); ok {
					ternTikzApplyPictureOpts(ctx, o)
					i = next
				}
			}
			for i < len(body) && unicode.IsSpace(rune(body[i])) {
				i++
			}
			if i < len(body) && body[i] == '{' {
				if b, next, ok := ternTikzGroup(body, i, '{', '}'); ok {
					if !ternTikzRun(ctx, b) {
						return false
					}
					i = next
				}
			}
		case "matrix", "pic", "graph", "datavisualization", "addplot",
			"def", "newcommand", "renewcommand", "providecommand",
			"pgfmathsetmacro", "pgfmathparse", "let":
			return false
		case "relax", "par", "noindent", "centering", "raggedright", "raggedleft",
			"strut", "usetikzlibrary", "tikzset", "tikzstyle", "selectfont",
			"tiny", "scriptsize", "footnotesize", "small", "normalsize",
			"large", "Large", "LARGE", "huge", "Huge",
			"bfseries", "mdseries", "itshape", "upshape", "rmfamily", "sffamily",
			"ttfamily", "color":
			i = ternTikzSkipGroups(body, i)
		default:
			return false
		}
	}
	return true
}

func ternTikzSVG(d *ternTikzDrawing) string {
	if !d.has {
		return ""
	}
	w := d.maxX - d.minX
	h := d.maxY - d.minY
	if w <= 0 || h <= 0 {
		w, h = max(w, 1), max(h, 1)
	}
	// Fit the picture to the panel's box: shrink large drawings to fit,
	// and grow small ones (a few cm) so the picture fills the width or
	// height without becoming a speck, up to 4x.
	const boxW, boxH = 440.0, 280.0
	scale := min(4.0, min(boxW/w, boxH/h))
	pad := 4.0
	W, H := w*scale+2*pad, h*scale+2*pad
	px := func(x float64) float64 { return (x-d.minX)*scale + pad }
	py := func(y float64) float64 { return (d.maxY-y)*scale + pad }
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2f" height="%.2f" viewBox="0 0 %.2f %.2f">`, W, H, W, H)
	for _, s := range d.shapes {
		var path strings.Builder
		for _, seg := range s.segs {
			switch seg.op {
			case 'M':
				fmt.Fprintf(&path, "M%.2f %.2f", px(seg.pts[0][0]), py(seg.pts[0][1]))
			case 'L':
				fmt.Fprintf(&path, "L%.2f %.2f", px(seg.pts[0][0]), py(seg.pts[0][1]))
			case 'C':
				fmt.Fprintf(&path, "C%.2f %.2f %.2f %.2f %.2f %.2f",
					px(seg.pts[0][0]), py(seg.pts[0][1]),
					px(seg.pts[1][0]), py(seg.pts[1][1]),
					px(seg.pts[2][0]), py(seg.pts[2][1]))
			case 'Z':
				path.WriteByte('Z')
			}
		}
		b.WriteString(`<path d="` + path.String() + `" fill="`)
		if s.fill == "" {
			b.WriteString("none")
		} else {
			b.WriteString(html.EscapeString(s.fill))
		}
		b.WriteString(`"`)
		if s.fill != "" && s.fillOpacity < 1 {
			fmt.Fprintf(&b, ` fill-opacity="%.3f"`, s.fillOpacity)
		}
		if s.stroke != "" {
			b.WriteString(` stroke="` + html.EscapeString(s.stroke) + `"`)
			fmt.Fprintf(&b, ` stroke-width="%.2f" stroke-linecap="round" stroke-linejoin="round"`, s.strokeWidth*scale)
			if s.strokeOpacity < 1 {
				fmt.Fprintf(&b, ` stroke-opacity="%.3f"`, s.strokeOpacity)
			}
			if s.dash != "" {
				dash := "6 4"
				switch s.dash {
				case "dotted", "densely dotted":
					dash = "1 4"
				case "loosely dotted":
					dash = "1 7"
				case "densely dashed":
					dash = "4 3"
				case "loosely dashed":
					dash = "7 7"
				case "dash dot", "dashdotted", "dash dot dot":
					dash = "6 3 1 3"
				}
				b.WriteString(` stroke-dasharray="` + dash + `"`)
			}
		}
		b.WriteString("/>")
	}
	for _, t := range d.texts {
		color := t.color
		if color == "" {
			color = "currentColor"
		}
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-family="sans-serif" font-size="%.2f" font-weight="%d" fill="%s" text-anchor="middle">%s</text>`,
			px(t.x), py(t.y)+t.size*scale*0.34, t.size*scale, t.weight, html.EscapeString(color), html.EscapeString(t.text))
	}
	b.WriteString("</svg>")
	return b.String()
}

func ternTikzRender(src string) (string, bool) {
	src = ternTikzStripComments(src)
	if ternTikzUnsupported(src) {
		return "", false
	}
	body, opts, ok := ternTikzPicture(src)
	if !ok || strings.TrimSpace(body) == "" {
		return "", false
	}
	body, ok = ternTikzExpandForeach(body, 0)
	if !ok {
		return "", false
	}
	ctx := &ternTikzCtx{
		nodes: map[string]ternTikzNode{}, colors: map[string]string{},
		scaleX: 1, scaleY: 1, style: ternTikzDefaultStyle(),
	}
	ternTikzApplyPictureOpts(ctx, opts)
	if !ternTikzRun(ctx, body) {
		return "", false
	}
	svg := ternTikzSVG(&ctx.drawing)
	return svg, svg != ""
}

var ternSVGCache = struct {
	sync.Mutex
	m   map[uint64]*ui.SVG
	seq []uint64
}{m: map[uint64]*ui.SVG{}}

func ternCachedSVG(src string) (*ui.SVG, bool) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(src))
	key := h.Sum64()
	ternSVGCache.Lock()
	defer ternSVGCache.Unlock()
	if svg := ternSVGCache.m[key]; svg != nil {
		return svg, true
	}
	svg, err := ui.ParseSVG([]byte(src))
	if err != nil {
		return nil, false
	}
	if len(ternSVGCache.seq) >= 64 {
		delete(ternSVGCache.m, ternSVGCache.seq[0])
		ternSVGCache.seq = ternSVGCache.seq[1:]
	}
	ternSVGCache.m[key] = svg
	ternSVGCache.seq = append(ternSVGCache.seq, key)
	return svg, true
}

func ternLooksLikeMath(code string) bool {
	trim := strings.TrimSpace(code)
	if trim == "" {
		return false
	}
	if strings.Contains(trim, `\begin{tikzpicture}`) || strings.Contains(trim, `\tikz`) {
		return false
	}
	for _, doc := range []string{`\documentclass`, `\begin{document}`, `\section{`, `\chapter{`, `\usepackage`} {
		if strings.Contains(trim, doc) {
			return false
		}
	}
	return true
}

func ternMathFenceBlock(size float32, fg, muted ui.Color, mono string) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		msgMathBlock(c, strings.TrimSpace(b.Code()), size, fg, muted, mono)
	}
}

func (a *App) ternTikzBlock(p *theme.Palette, size float32, fg, muted ui.Color, mono string, latex bool, fallback func(c *ui.Context, b *markdown.CodeBlockView)) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		code := b.Code()
		if latex && !strings.Contains(code, `\begin{tikzpicture}`) && !strings.Contains(code, `\tikz`) {
			if ternLooksLikeMath(code) {
				msgMathBlock(c, strings.TrimSpace(code), size, fg, muted, mono)
				return
			}
			ternFallbackCode(c, b, fallback)
			return
		}
		svgSrc, ok := ternTikzRenderCached(code)
		if !ok {
			ternFallbackCode(c, b, fallback)
			return
		}
		svg, ok := ternCachedSVG(svgSrc)
		if !ok {
			ternFallbackCode(c, b, fallback)
			return
		}
		box := ternFigureFrame(c, p)
		st := ui.Local(box, "tern-tikz", func() ternFigureState {
			return *newTernFigureState()
		})
		box.Children(func() {
			title := "TikZ"
			if latex {
				title = "LaTeX · TikZ"
			}
			head := ternFigureHeaderTagged(c, p, title, "Vector")
			head.Children(func() {
				prev, src := ternSegSwitch(c, p, "Preview", "Source", st.source)
				if prev && st.source {
					st.source = false
					c.Invalidate()
				}
				if src && !st.source {
					st.source = true
					c.Invalidate()
				}
				if ternCopyButton(c, p, ternCopied(c, st)) {
					ternCopyAction(c, b, st)
				}
			})
			if st.source {
				ternSourceBody(c, b)
				return
			}
			stage := ui.Box(c).AlignSelf(ui.Stretch).MinWidth(0).Height(320).Clip()
			stage.Children(func() {
				sc := ui.ScrollBoth(c).AlignSelf(ui.Stretch).Height(320)
				azZoomInput(sc, &st.zoom, 0.5, 4, 0.25, true)
				sc.Children(func() {
					ui.Column(c).AlignItems(ui.Center).Justify(ui.Center).Padding(18).TextColor(fg).Children(func() {
						w, h := svg.Size()
						ui.Image(c, svg).Width(w * st.zoom).Height(h * st.zoom).Fit(ui.Contain)
					})
				})
				ternFloatingHUD(c, p).Children(func() {
					if ternHeaderButton(c, p, ternIcZoomOut, "Zoom out", false, st.zoom <= 0.5) {
						st.zoom = max(float32(0.5), st.zoom-0.25)
					}
					ui.Text(c, fmt.Sprintf("%d%%", int(st.zoom*100+0.5))).Font(theme.FontMono).FontSize(10.5).
						TextColor(p.MutedForeground).FontFeatures("tnum").Padding(0, 4).Unselectable()
					if ternHeaderButton(c, p, ternIcZoomIn, "Zoom in", false, st.zoom >= 4) {
						st.zoom = min(float32(4), st.zoom+0.25)
					}
					if ternHeaderButton(c, p, ternIcReset, "Reset", false, st.zoom == 1) {
						st.zoom = 1
					}
				})
			})
		})
	}
}
