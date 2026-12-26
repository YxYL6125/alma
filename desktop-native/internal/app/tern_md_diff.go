package app

// Diff and patch fences drawn as file sections with line numbers,
// add/delete tints, word-level emphasis and a unified/split toggle.

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

type ternDiffLine struct {
	kind    byte // ' ', '+', '-', '\\'
	text    string
	oldNo   int
	newNo   int
	oldOK   bool
	newOK   bool
	hlStart int // byte offsets in text, -1 when none
	hlEnd   int
}

type ternDiffHunk struct {
	header   string
	oldStart int
	newStart int
	oldKnown bool
	newKnown bool
	lines    []ternDiffLine
}

type ternDiffFile struct {
	path   string
	header []string
	hunks  []ternDiffHunk
	digits int
}

type ternDiffState struct {
	unified  map[int]bool
	copiedAt time.Time
}

func ternDiffHeader(line string) bool {
	for _, p := range []string{"diff ", "index ", "--- ", "+++ ", "new file", "deleted file", "similarity", "rename"} {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func ternDiffHeaderPath(line, marker, prefix string) string {
	if !strings.HasPrefix(line, marker) {
		return ""
	}
	p := strings.SplitN(strings.TrimPrefix(line, marker), "\t", 2)[0]
	p = strings.TrimRight(p, " \t")
	p = strings.TrimPrefix(p, prefix)
	return p
}

func ternDiffSectionPath(header []string) string {
	for _, line := range header {
		if p := ternDiffHeaderPath(line, "+++ ", "b/"); p != "" {
			if p == "/dev/null" {
				for _, line := range header {
					if q := ternDiffHeaderPath(line, "--- ", "a/"); q != "" {
						return q
					}
				}
				return ""
			}
			return p
		}
	}
	for _, line := range header {
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			if at := strings.LastIndex(rest, " b/"); at >= 0 {
				return strings.TrimSpace(rest[at+3:])
			}
		}
	}
	return ""
}

func ternDiffHunkStarts(line string) (old, new int, oldOK, newOK bool) {
	inner := strings.TrimPrefix(line, "@@")
	if at := strings.Index(inner, "@@"); at >= 0 {
		inner = inner[:at]
	}
	for _, f := range strings.Fields(inner) {
		if rest, ok := strings.CutPrefix(f, "-"); ok {
			v := strings.SplitN(rest, ",", 2)[0]
			if n, err := strconv.Atoi(v); err == nil {
				old, oldOK = n, true
			}
		} else if rest, ok := strings.CutPrefix(f, "+"); ok {
			v := strings.SplitN(rest, ",", 2)[0]
			if n, err := strconv.Atoi(v); err == nil {
				new, newOK = n, true
			}
		}
	}
	return
}

func ternParseDiff(info, text string) []ternDiffFile {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	infoPath := ""
	if f := strings.Fields(info); len(f) > 1 {
		infoPath = f[1]
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	var files []ternDiffFile
	var file ternDiffFile
	old, new := 0, 0
	oldOK, newOK := false, false
	changed := false
	for k, line := range lines {
		inHunk := len(file.hunks) > 0
		nextPlus := k+1 < len(lines) && strings.HasPrefix(lines[k+1], "+++ ")
		startsFile := strings.HasPrefix(line, "diff ") || (inHunk && strings.HasPrefix(line, "--- ") && nextPlus)
		if startsFile && (inHunk || len(file.header) > 0) {
			files = append(files, file)
			file = ternDiffFile{}
			old, new, oldOK, newOK = 0, 0, false, false
		}
		if startsFile || (!inHunk && ternDiffHeader(line)) {
			file.header = append(file.header, line)
			continue
		}
		if strings.HasPrefix(line, "@@") {
			old, new, oldOK, newOK = ternDiffHunkStarts(line)
			changed = true
			file.hunks = append(file.hunks, ternDiffHunk{header: line, oldStart: old, newStart: new, oldKnown: oldOK, newKnown: newOK})
			continue
		}
		if len(file.hunks) == 0 {
			file.hunks = append(file.hunks, ternDiffHunk{})
		}
		kind, body := byte(' '), line
		if len(line) > 0 {
			switch line[0] {
			case '+':
				kind, body = '+', line[1:]
			case '-':
				kind, body = '-', line[1:]
			case '\\':
				kind, body = '\\', line[1:]
			default:
				body = strings.TrimPrefix(line, " ")
			}
		}
		if kind == '+' || kind == '-' {
			changed = true
		}
		dl := ternDiffLine{kind: kind, text: body, hlStart: -1, hlEnd: -1}
		switch kind {
		case ' ':
			dl.oldNo, dl.oldOK, dl.newNo, dl.newOK = old, oldOK, new, newOK
			if oldOK {
				old++
			}
			if newOK {
				new++
			}
		case '+':
			dl.newNo, dl.newOK = new, newOK
			if newOK {
				new++
			}
		case '-':
			dl.oldNo, dl.oldOK = old, oldOK
			if oldOK {
				old++
			}
		}
		h := &file.hunks[len(file.hunks)-1]
		h.lines = append(h.lines, dl)
	}
	files = append(files, file)
	if !changed {
		return nil
	}
	out := files[:0]
	for i := range files {
		f := files[i]
		if len(f.hunks) == 0 && len(f.header) == 0 {
			continue
		}
		if i == 0 && infoPath != "" {
			f.path = infoPath
		} else {
			f.path = ternDiffSectionPath(f.header)
		}
		for hi := range f.hunks {
			h := &f.hunks[hi]
			ternDiffEmphasize(h)
			for _, l := range h.lines {
				for _, n := range []int{l.oldNo, l.newNo} {
					if d := len(strconv.Itoa(n)); n > 0 && d > f.digits {
						f.digits = d
					}
				}
			}
		}
		out = append(out, f)
	}
	return out
}

type ternDiffToken struct {
	start, end int
}

func ternDiffTokens(s string) []ternDiffToken {
	var out []ternDiffToken
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		j := i + w
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			for j < len(s) {
				r2, w2 := utf8.DecodeRuneInString(s[j:])
				if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) && r2 != '_' {
					break
				}
				j += w2
			}
		} else if unicode.IsSpace(r) {
			for j < len(s) {
				r2, w2 := utf8.DecodeRuneInString(s[j:])
				if !unicode.IsSpace(r2) {
					break
				}
				j += w2
			}
		}
		out = append(out, ternDiffToken{i, j})
		i = j
	}
	return out
}

func ternWordDiff(a, b string) (a0, a1, b0, b1 int) {
	ta, tb := ternDiffTokens(a), ternDiffTokens(b)
	pre := 0
	for pre < len(ta) && pre < len(tb) && a[ta[pre].start:ta[pre].end] == b[tb[pre].start:tb[pre].end] {
		pre++
	}
	suf := 0
	for suf < len(ta)-pre && suf < len(tb)-pre {
		x := ta[len(ta)-1-suf]
		y := tb[len(tb)-1-suf]
		if a[x.start:x.end] != b[y.start:y.end] {
			break
		}
		suf++
	}
	if pre == len(ta) && pre == len(tb) {
		return 0, 0, 0, 0
	}
	if pre < len(ta)-suf {
		a0, a1 = ta[pre].start, ta[len(ta)-suf-1].end
	}
	if pre < len(tb)-suf {
		b0, b1 = tb[pre].start, tb[len(tb)-suf-1].end
	}
	return
}

func ternDiffEmphasize(h *ternDiffHunk) {
	for i := 0; i < len(h.lines); {
		if h.lines[i].kind != '-' && h.lines[i].kind != '+' {
			i++
			continue
		}
		var dels, adds []int
		for i < len(h.lines) && h.lines[i].kind == '-' {
			dels = append(dels, i)
			i++
		}
		for i < len(h.lines) && h.lines[i].kind == '+' {
			adds = append(adds, i)
			i++
		}
		for k := 0; k < len(dels) && k < len(adds); k++ {
			d, a := &h.lines[dels[k]], &h.lines[adds[k]]
			a0, a1, b0, b1 := ternWordDiff(d.text, a.text)
			d.hlStart, d.hlEnd = a0, a1
			a.hlStart, a.hlEnd = b0, b1
		}
	}
}

func ternDiffTone(p *theme.Palette, kind byte) ui.Color {
	switch kind {
	case '+':
		return ternSuccess(p)
	case '-':
		return ternDanger(p)
	case '\\':
		return p.MutedForeground
	}
	return p.Foreground
}

// ternDiffLineTint is an added or removed line's row wash: the exact tints
// hdcDiff gives the Edit tool's diff (hdc_items.go), so Tern diffs read
// like Alma's own.
func ternDiffLineTint(kind byte) ui.Color {
	switch kind {
	case '+':
		return ui.Hex("#87ae8d").Alpha(0.15)
	case '-':
		return ui.Hex("#b17d78").Alpha(0.15)
	}
	return ui.Color{}
}

func ternDiffSpans(text string, start, end int, tone ui.Color, p *theme.Palette) []ui.Span {
	if start < 0 || end <= start || start >= len(text) {
		return []ui.Span{{Text: text, Font: theme.FontMono, Size: 12, Color: p.Foreground}}
	}
	if end > len(text) {
		end = len(text)
	}
	spans := make([]ui.Span, 0, 3)
	if start > 0 {
		spans = append(spans, ui.Span{Text: text[:start], Font: theme.FontMono, Size: 12, Color: p.Foreground})
	}
	spans = append(spans, ui.Span{Text: text[start:end], Font: theme.FontMono, Size: 12, Color: p.Foreground,
		Background: tone.Alpha(0.28), Radius: 3})
	if end < len(text) {
		spans = append(spans, ui.Span{Text: text[end:], Font: theme.FontMono, Size: 12, Color: p.Foreground})
	}
	return spans
}

func ternDiffFileStats(file ternDiffFile) (adds, dels int) {
	for _, h := range file.hunks {
		for _, l := range h.lines {
			if l.kind == '+' {
				adds++
			} else if l.kind == '-' {
				dels++
			}
		}
	}
	return adds, dels
}

func (a *App) ternDiffBlock(p *theme.Palette, fallback func(c *ui.Context, b *markdown.CodeBlockView)) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		files := ternParseDiffCached(b.Info, b.Code())
		if len(files) == 0 {
			ternFallbackCode(c, b, fallback)
			return
		}
		box := ternFigureFrame(c, p)
		st := ui.Local(box, "tern-diff", func() ternDiffState {
			return ternDiffState{unified: map[int]bool{}}
		})
		wash := p.Muted.Alpha(0.36)
		if p.Dark {
			wash = p.Muted.Alpha(0.26)
		}
		box.Children(func() {
			for idx, file := range files {
				unified := true
				if v, ok := st.unified[idx]; ok {
					unified = v
				}
				if b.Open {
					unified = true
				}
				adds, dels := ternDiffFileStats(file)
				section := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
				if idx > 0 {
					section.BorderWidth(1, 0, 0, 0).BorderColor(p.CodeBlockEdge)
				}
				section.Children(func() {
					head := ui.Row(c).Height(34).MinWidth(0).AlignItems(ui.Center).Gap(6).PaddingStart(10).PaddingEnd(8).
						Background(wash).BorderWidth(0, 0, 1, 0).BorderColor(p.CodeBlockEdge)
					head.Children(func() {
						name := file.path
						if name == "" {
							name = "diff"
						}
						chip := ui.ButtonBase(c).Padding(2.5, 6).Radius(radiusSm).Gap(5).AlignItems(ui.Center).Label(name).
							Shrink(1).MinWidth(0)
						if file.path != "" {
							chip.Cursor(ui.CursorPointer)
						}
						if file.path != "" && chip.Hovered() {
							chip.Background(p.Muted)
						}
						chip.Children(func() {
							ui.Icon(c, ternIcFile).Size(12, 12).TextColor(p.MutedForeground).Shrink(0)
							ui.Text(c, name).Font(theme.FontMono).FontSize(11.5).FontWeight(500).TextColor(p.Foreground).Unselectable().
								SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
						})
						if chip.Clicked() && file.path != "" && a != nil {
							a.tsOpenFileRef(file.path)
						}
						if adds > 0 || dels > 0 {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
								if adds > 0 {
									okCol := ternSuccess(p)
									ui.Box(c).Padding(1.5, 5).Radius(5).Background(okCol.Alpha(0.11)).Children(func() {
										ui.Text(c, "+"+strconv.Itoa(adds)).Font(theme.FontMono).FontSize(10.5).FontWeight(600).
											TextColor(okCol).FontFeatures("tnum").Unselectable()
									})
								}
								if dels > 0 {
									badCol := ternDanger(p)
									ui.Box(c).Padding(1.5, 5).Radius(5).Background(badCol.Alpha(0.11)).Children(func() {
										ui.Text(c, "\u2212"+strconv.Itoa(dels)).Font(theme.FontMono).FontSize(10.5).FontWeight(600).
											TextColor(badCol).FontFeatures("tnum").Unselectable()
									})
								}
							})
						}
						ui.Spacer(c)
						if !b.Open {
							active := 0
							if !unified {
								active = 1
							}
							if clicked := ternSegmented(c, p, []string{"Unified", "Split"}, active); clicked >= 0 && clicked != active {
								st.unified[idx] = clicked == 0
								c.Invalidate()
							}
						}
						if ternCopyButton(c, p, ternCopied(c, &ternFigureState{copiedAt: st.copiedAt})) {
							c.WriteClipboard(strings.TrimSuffix(b.Code(), "\n"))
							st.copiedAt = c.Now()
							c.After(2 * time.Second)
						}
					})
					body := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
					body.Children(func() {
						for _, hunk := range file.hunks {
							if unified {
								ternDiffUnified(c, p, file, hunk)
							} else {
								ternDiffSplit(c, p, file, hunk)
							}
						}
					})
				})
			}
		})
	}
}

func ternDiffRow(c *ui.Context, p *theme.Palette, bg ui.Color, oldNo, newNo int, oldOK, newOK bool, digits int, sign byte, text string, hlStart, hlEnd int, tone ui.Color) ui.Element {
	row := ui.Row(c).AlignItems(ui.Start).AlignSelf(ui.Stretch).MinWidth(0).Padding(2.5, 10)
	if bg.A > 0 {
		row.Background(bg)
	} else if row.Hovered() {
		row.Background(p.Foreground.Alpha(0.025))
	}
	row.Children(func() {
		if digits > 0 {
			gutter := ui.Row(c).AlignItems(ui.Start).Shrink(0).PaddingEnd(8).Margin(0, 8, 0, 0).
				BorderWidth(0, 1, 0, 0).BorderColor(p.CodeBlockEdge.Alpha(0.75))
			gutter.Children(func() {
				num := func(n int, ok bool) {
					s := ""
					if ok {
						s = strconv.Itoa(n)
					}
					ui.Text(c, s).Font(theme.FontMono).FontSize(11).LineHeight(1.55).TextColor(p.MutedForeground.Alpha(0.75)).
						FontFeatures("tnum").Width(float32(digits)*7 + 8).TextAlign(ui.End).Shrink(0).Unselectable()
				}
				num(oldNo, oldOK)
				num(newNo, newOK)
			})
		}
		signCol := ui.Text(c, string(sign)).Font(theme.FontMono).FontSize(12).LineHeight(1.55).
			TextColor(tone).Width(14).Shrink(0).Unselectable()
		if sign == ' ' {
			signCol.TextColor(p.MutedForeground.Alpha(0.42))
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.RichText(c, ternDiffSpans(text, hlStart, hlEnd, tone, p)...).LineHeight(1.55).Wrap()
		})
	})
	return row
}

func ternDiffUnified(c *ui.Context, p *theme.Palette, file ternDiffFile, hunk ternDiffHunk) {
	if hunk.header != "" || !hunk.oldKnown {
		head := hunk.header
		if head == "" {
			head = "⋯"
		}
		ui.Box(c).AlignSelf(ui.Stretch).Background(p.Muted.Alpha(0.32)).
			BorderWidth(1, 0, 1, 0).BorderColor(p.CodeBlockEdge.Alpha(0.65)).Padding(3.5, 10).Children(func() {
			ui.Text(c, head).Font(theme.FontMono).FontSize(10.5).TextColor(p.MutedForeground).FontFeatures("tnum").NoWrap()
		})
	}
	for _, line := range hunk.lines {
		bg := ternDiffLineTint(line.kind)
		sign := byte(' ')
		if line.kind == '+' {
			sign = '+'
		} else if line.kind == '-' {
			sign = '-'
		} else if line.kind == '\\' {
			bg = p.Muted.Alpha(0.35)
		}
		ternDiffRow(c, p, bg, line.oldNo, line.newNo, line.oldOK, line.newOK, file.digits, sign, line.text, line.hlStart, line.hlEnd, ternDiffTone(p, line.kind))
	}
}

func ternDiffCell(c *ui.Context, p *theme.Palette, file ternDiffFile, line *ternDiffLine, class, side byte) ui.Element {
	col := ui.Column(c).Grow(1).Basis(0).Shrink(1).MinWidth(0)
	if side == 'n' {
		col.BorderWidth(0, 0, 0, 1).BorderColor(p.CodeBlockEdge.Alpha(0.75))
	}
	if class == 0 {
		col.Background(p.Muted.Alpha(0.20)).Height(23)
		return col
	}
	bg := ternDiffLineTint(class)
	sign := byte(' ')
	if class == '+' {
		sign = '+'
	} else if class == '-' {
		sign = '-'
	}
	if bg.A > 0 {
		col.Background(bg)
	}
	col.Children(func() {
		if line == nil {
			ui.Box(c).Height(23)
			return
		}
		row := ui.Row(c).AlignItems(ui.Start).AlignSelf(ui.Stretch).MinWidth(0).Padding(2.5, 10)
		if bg.A > 0 {
			row.Background(bg)
		}
		row.Children(func() {
			if file.digits > 0 {
				n, ok := line.oldNo, line.oldOK
				if side == 'n' {
					n, ok = line.newNo, line.newOK
				}
				s := ""
				if ok {
					s = strconv.Itoa(n)
				}
				ui.Text(c, s).Font(theme.FontMono).FontSize(11).LineHeight(1.55).TextColor(p.MutedForeground.Alpha(0.75)).
					FontFeatures("tnum").Width(float32(file.digits)*7+8).TextAlign(ui.End).PaddingEnd(6).Margin(0, 6, 0, 0).
					BorderWidth(0, 1, 0, 0).BorderColor(p.CodeBlockEdge.Alpha(0.7)).Shrink(0).Unselectable()
			}
			ui.Text(c, string(sign)).Font(theme.FontMono).FontSize(12).LineHeight(1.55).
				TextColor(ternDiffTone(p, class)).Width(14).Shrink(0).Unselectable()
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.RichText(c, ternDiffSpans(line.text, line.hlStart, line.hlEnd, ternDiffTone(p, class), p)...).LineHeight(1.55).Wrap()
			})
		})
	})
	return col
}

func ternDiffSplit(c *ui.Context, p *theme.Palette, file ternDiffFile, hunk ternDiffHunk) {
	if hunk.header != "" || !hunk.oldKnown {
		head := hunk.header
		if head == "" {
			head = "⋯"
		}
		ui.Box(c).AlignSelf(ui.Stretch).Background(p.Muted.Alpha(0.32)).
			BorderWidth(1, 0, 1, 0).BorderColor(p.CodeBlockEdge.Alpha(0.65)).Padding(3.5, 10).Children(func() {
			ui.Text(c, head).Font(theme.FontMono).FontSize(10.5).TextColor(p.MutedForeground).FontFeatures("tnum").NoWrap()
		})
	}
	for i := 0; i < len(hunk.lines); {
		l := hunk.lines[i]
		if l.kind == ' ' {
			row := ui.Row(c).AlignSelf(ui.Stretch).MinWidth(0)
			row.Children(func() {
				ternDiffCell(c, p, file, &l, ' ', 'o')
				ternDiffCell(c, p, file, &l, ' ', 'n')
			})
			i++
			continue
		}
		if l.kind == '\\' {
			ternDiffRow(c, p, p.Muted.Alpha(0.45), 0, 0, false, false, 0, ' ', l.text, -1, -1, p.MutedForeground)
			i++
			continue
		}
		var dels, adds []ternDiffLine
		for i < len(hunk.lines) && hunk.lines[i].kind == '-' {
			dels = append(dels, hunk.lines[i])
			i++
		}
		for i < len(hunk.lines) && hunk.lines[i].kind == '+' {
			adds = append(adds, hunk.lines[i])
			i++
		}
		n := max(len(dels), len(adds))
		for k := 0; k < n; k++ {
			row := ui.Row(c).AlignSelf(ui.Stretch).MinWidth(0)
			row.Children(func() {
				if k < len(dels) {
					ternDiffCell(c, p, file, &dels[k], '-', 'o')
				} else {
					ternDiffCell(c, p, file, nil, 0, 0)
				}
				if k < len(adds) {
					ternDiffCell(c, p, file, &adds[k], '+', 'n')
				} else {
					ternDiffCell(c, p, file, nil, 0, 0)
				}
			})
		}
	}
}
