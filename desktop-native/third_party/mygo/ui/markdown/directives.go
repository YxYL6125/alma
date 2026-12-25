package markdown

// Tern's :::directive blocks: callouts, folds, tabs, columns, cards,
// steppers, stat tiles and file trees, drawn with the surrounding
// Markdown theme.

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

var (
	directiveFileIcon   = lucideIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`)
	directiveFolderIcon = lucideIcon(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
	directiveCommitIcon = lucideIcon(`<circle cx="12" cy="12" r="3"/><path d="M3 12h6"/><path d="M15 12h6"/>`)
	directiveStarIcon   = lucideIcon(`<path d="m12 3 2.7 5.5 6 .9-4.4 4.2 1 6L12 16.8 6.7 19.6l1-6L3.3 9.4l6-.9z"/>`)
)

var directiveCalloutTitles = map[string]string{
	"note": "Note", "tip": "Tip", "important": "Important",
	"warning": "Warning", "caution": "Caution", "insight": "Insight",
}

func directiveTone(th *Theme, kind string) Color {
	switch kind {
	case "tip":
		return th.Alert[1]
	case "important":
		return th.Alert[2]
	case "warning":
		return th.Alert[3]
	case "caution":
		return th.Alert[4]
	case "insight":
		return th.Alert[0].Mix(th.Alert[1], 0.55)
	default:
		return th.Alert[0]
	}
}

func directiveCalloutIcon(kind string) *ui.SVG {
	switch kind {
	case "tip":
		return alertIcons[1]
	case "important":
		return alertIcons[2]
	case "warning":
		return alertIcons[3]
	case "caution":
		return alertIcons[4]
	case "insight":
		return directiveStarIcon
	default:
		return alertIcons[0]
	}
}

type directivePane struct {
	block  int
	title  string
	blocks []int
}

type directiveAnimKey struct {
	kind string
	at   int
}

// directiveFgKey keys the 150ms text color fade of directive controls, as
// Alma's ghost buttons fade their hover.
type directiveFgKey struct{}

func (st *viewState) directiveChildren(i int) []int {
	d := st.doc
	var out []int
	for j := i + 1; j < d.Block(i).Next; j = d.Block(j).Next {
		out = append(out, j)
	}
	return out
}

// directiveRunEnd returns the last consecutive sibling pane directive of
// the same name, or first when it is alone.
func (st *viewState) directiveRunEnd(first, to int) int {
	d := st.doc
	name := d.Block(first).Directive
	last := first
	for j := d.Block(first).Next; j < to && d.Block(j).Parent == d.Block(first).Parent; j = d.Block(j).Next {
		b := d.Block(j)
		if b.Kind != parser.Directive || b.Directive != name {
			break
		}
		last = j
	}
	return last
}

func (st *viewState) directivePanes(i int, pane string) []directivePane {
	d := st.doc
	children := st.directiveChildren(i)
	first := -1
	for k, j := range children {
		if b := d.Block(j); b.Kind == parser.Directive && b.Directive == pane {
			first = k
			break
		}
	}
	if first < 0 {
		return nil
	}
	var out []directivePane
	lead := children[:first]
	for k := first; k < len(children); k++ {
		j := children[k]
		b := d.Block(j)
		if b.Kind == parser.Directive && b.Directive == pane {
			p := directivePane{block: j, title: b.Title}
			if len(out) == 0 {
				p.blocks = append(p.blocks, lead...)
			}
			p.blocks = append(p.blocks, st.directiveChildren(j)...)
			out = append(out, p)
		} else if len(out) > 0 {
			out[len(out)-1].blocks = append(out[len(out)-1].blocks, j)
		}
	}
	return out
}

func (st *viewState) directiveRunPanes(first, last int, pane string) []directivePane {
	d := st.doc
	var out []directivePane
	for j := first; j <= last; j = d.Block(j).Next {
		b := d.Block(j)
		if b.Kind == parser.Directive && b.Directive == pane {
			out = append(out, directivePane{block: j, title: b.Title, blocks: st.directiveChildren(j)})
		}
	}
	return out
}

// directiveBlocks renders a list of block indices, keeping consecutive
// runs together so nested pane directives still group.
func (st *viewState) directiveBlocks(c *ui.Context, ids []int, base spanStyle) ui.Element {
	th := &st.th
	col := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.5))
	return col.Children(func() {
		d := st.doc
		for k := 0; k < len(ids); {
			start := ids[k]
			end := k
			for end+1 < len(ids) && d.Block(ids[end]).Next == ids[end+1] {
				end++
			}
			to := d.Block(ids[end]).Next
			ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Children(func() {
				st.blockRange(c, start, to, false, false, base)
			})
			k = end + 1
		}
	})
}

func (st *viewState) directiveGroupBlock(c *ui.Context, first, last int, base spanStyle) ui.Element {
	d := st.doc
	b := d.Block(first)
	name := b.Directive
	pane := name
	switch name {
	case "cards":
		pane = "card"
	case "tabs":
		pane = "tab"
	case "columns":
		pane = "column"
	}
	var panes []directivePane
	if name == "card" || name == "tab" || name == "column" {
		if last > first {
			panes = st.directiveRunPanes(first, last, pane)
		} else {
			panes = []directivePane{{block: first, title: b.Title, blocks: st.directiveChildren(first)}}
		}
	} else {
		panes = st.directivePanes(first, pane)
		if len(panes) == 0 {
			return st.directiveBlocks(c, st.directiveChildren(first), base)
		}
	}
	switch pane {
	case "tab":
		return st.directiveTabs(c, panes, base)
	case "column":
		return st.directiveColumns(c, panes, base)
	default:
		return st.directiveCards(c, panes, base)
	}
}

func (st *viewState) directiveBlock(c *ui.Context, i int, base spanStyle) ui.Element {
	b := st.doc.Block(i)
	switch b.Directive {
	case "cards", "tabs", "columns", "card", "tab", "column":
		return st.directiveGroupBlock(c, i, i, base)
	case "steps":
		return st.directiveSteps(c, i, base)
	case "stats":
		return st.directiveStats(c, i, base)
	case "tree":
		return st.directiveTree(c, i, base)
	case "details":
		return st.directiveDetails(c, i, base)
	default:
		return st.directiveCallout(c, i, b, base)
	}
}

func (st *viewState) directiveCards(c *ui.Context, panes []directivePane, base spanStyle) ui.Element {
	th := &st.th
	row := ui.Row(c).Wrap().Gap(th.em(0.85)).AlignItems(ui.Stretch).AlignSelf(ui.Stretch).MinWidth(0)
	basis := max(float32(220), th.em(16.5))
	return row.Children(func() {
		for _, p := range panes {
			card := ui.Column(c).Basis(basis).Grow(1).Shrink(1).MinWidth(0).
				Padding(th.em(0.75), th.em(0.9)).Radius(th.CodeBlockRadius).
				Background(th.CodeBlockBackground).Border(1, th.CodeBlockBorder)
			card.Children(func() {
				if p.title != "" {
					head := ui.Text(c, p.title).FontSize(th.FontSize).FontWeight(th.StrongWeight).TextColor(th.Text).Margin(0, 0, th.em(0.4), 0)
					st.note(head.ID(), p.block, -1)
				}
				st.directiveBlocks(c, p.blocks, base)
			})
		}
	})
}

func (st *viewState) directiveColumns(c *ui.Context, panes []directivePane, base spanStyle) ui.Element {
	th := &st.th
	row := ui.Row(c).Wrap().GapX(th.em(1.5)).GapY(th.em(0.85)).AlignItems(ui.Start).AlignSelf(ui.Stretch).MinWidth(0)
	basis := max(float32(200), th.em(15))
	return row.Children(func() {
		for _, p := range panes {
			col := ui.Column(c).Basis(basis).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch)
			col.Children(func() {
				if p.title != "" {
					head := ui.Text(c, p.title).FontSize(th.FontSize).FontWeight(th.StrongWeight).TextColor(th.Text).Margin(0, 0, th.em(0.35), 0)
					st.note(head.ID(), p.block, -1)
				}
				col.Children(func() { st.directiveBlocks(c, p.blocks, base) })
			})
		}
	})
}

func (st *viewState) directiveTabs(c *ui.Context, panes []directivePane, base spanStyle) ui.Element {
	th := &st.th
	if st.dirTabs == nil {
		st.dirTabs = map[int]int{}
	}
	key := panes[0].block
	chosen := st.dirTabs[key]
	if chosen < 0 || chosen >= len(panes) {
		chosen = 0
	}
	group := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
	return group.Children(func() {
		sc := ui.ScrollHorizontal(c).AlignSelf(ui.Stretch)
		sc.Children(func() {
			strip := ui.Row(c).Gap(2).BorderWidth(0, 0, 1, 0).BorderColor(th.Rule).AlignItems(ui.End)
			strip.Children(func() {
				for idx, p := range panes {
					label := p.title
					if label == "" {
						label = "Tab " + strconv.Itoa(idx+1)
					}
					active := idx == chosen
					btn := ui.ButtonBase(c).Padding(th.em(0.45), th.em(0.7)).Shrink(0).Cursor(ui.CursorPointer).Label(label)
					if active {
						btn.BorderWidth(0, 0, 1.5, 0).BorderColor(th.Link)
					}
					fg := th.Muted
					if active || btn.Hovered() {
						fg = th.Text
					}
					fg = btn.AnimateColor(directiveFgKey{}, fg, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
					weight := 500
					if active {
						weight = th.StrongWeight
					}
					btn.Children(func() {
						ui.Text(c, label).FontSize(th.FontSize).FontWeight(weight).TextColor(fg).Unselectable()
					})
					if btn.Clicked() {
						st.dirTabs[key] = idx
						c.Invalidate()
					}
					st.note(btn.ID(), p.block, 0)
				}
			})
		})
		ui.Column(c).MinWidth(0).Margin(th.em(0.6), 0, 0, 0).Children(func() {
			st.directiveBlocks(c, panes[chosen].blocks, base)
		})
	})
}

func (st *viewState) directiveDetails(c *ui.Context, i int, base spanStyle) ui.Element {
	th := &st.th
	b := st.doc.Block(i)
	summary := b.Title
	if summary == "" {
		summary = "Details"
	}
	if st.details == nil {
		st.details = map[int]bool{}
	}
	open := st.details[b.Start]
	box := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
	return box.Children(func() {
		btn := ui.ButtonBase(c).AlignSelf(ui.Start).AlignItems(ui.Center).Gap(th.em(0.35)).Label(summary)
		btn.Children(func() {
			size := th.em(0.85)
			ic := ui.Icon(c, chevronIcon).Size(size, size).TextColor(th.Muted)
			deg := float32(0)
			if c.Direction() == ui.RightToLeft {
				deg = 180
			}
			if open {
				deg = 90
			}
			ic.TransformOrigin(0.5, 0.5).Rotate(ic.AnimateWith(directiveAnimKey{"details", b.Start}, deg, 180*time.Millisecond, detailsEase))
			txt := ui.Text(c, summary).FontSize(th.FontSize).FontWeight(500).TextColor(th.Text)
			st.note(txt.ID(), i, -1)
		})
		if btn.Clicked() {
			open = !open
			st.details[b.Start] = open
			c.Invalidate()
		}
		if !open {
			return
		}
		ui.Column(c).PaddingStart(th.em(1.2)).Margin(th.em(0.5), 0, 0, 0).MinWidth(0).Children(func() {
			st.directiveBlocks(c, st.directiveChildren(i), base)
		})
	})
}

func (st *viewState) directiveCallout(c *ui.Context, i int, b *parser.Block, base spanStyle) ui.Element {
	th := &st.th
	kind := b.Directive
	tone := directiveTone(th, kind)
	title := b.Title
	if title == "" {
		title = directiveCalloutTitles[kind]
		if title == "" {
			title = "Note"
		}
	}
	box := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).BorderStartWidth(th.QuoteBarWidth).BorderColor(tone).
		PaddingStart(th.em(th.QuotePadding)).TextColor(th.Text)
	return box.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(th.em(0.45)).Children(func() {
			size := th.em(1)
			ui.Icon(c, directiveCalloutIcon(kind)).Size(size, size).TextColor(tone)
			txt := ui.Text(c, title).FontSize(th.FontSize).FontWeight(th.StrongWeight).TextColor(tone)
			st.note(txt.ID(), i, -1)
		})
		if len(st.directiveChildren(i)) > 0 {
			ui.Column(c).Margin(th.em(0.4), 0, 0, 0).MinWidth(0).Children(func() {
				st.directiveBlocks(c, st.directiveChildren(i), base)
			})
		}
	})
}

func (st *viewState) directiveItemBlocks(c *ui.Context, item int, base spanStyle, skip int) {
	d := st.doc
	th := &st.th
	col := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.25))
	col.Children(func() {
		first := true
		for j := item + 1; j < d.Block(item).Next; j = d.Block(j).Next {
			if d.Block(j).Kind == parser.FootnoteDefinition {
				continue
			}
			if first && d.Block(j).Kind == parser.Paragraph && skip > 0 {
				st.paraSkip = skip
			}
			ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Children(func() {
				st.blockRange(c, j, d.Block(j).Next, false, false, base)
			})
			st.paraSkip = 0
			first = false
		}
	})
}

func directiveStepStatus(d *parser.Document, item int) (string, int) {
	b := d.Block(item)
	switch b.Task {
	case parser.Checked:
		return "done", 0
	case parser.Unchecked:
		return "pending", 0
	}
	first := -1
	for j := item + 1; j < b.Next; j = d.Block(j).Next {
		if d.Block(j).Kind == parser.Paragraph {
			first = j
			break
		}
	}
	if first < 0 {
		return "pending", 0
	}
	text := strings.TrimLeft(parser.PlainText(d.Inlines(first)), " \t")
	markers := []struct{ prefix, status string }{
		{"[x]", "done"}, {"[X]", "done"}, {"[!]", "failed"},
		{"✓", "done"}, {"✔", "done"}, {"✗", "failed"}, {"✘", "failed"}, {"○", "pending"},
	}
	for _, m := range markers {
		if !strings.HasPrefix(text, m.prefix) {
			continue
		}
		skip := utf8.RuneCountInString(m.prefix)
		for _, r := range text[len(m.prefix):] {
			if r != ' ' && r != '\t' {
				break
			}
			skip++
		}
		return m.status, skip
	}
	return "pending", 0
}

func directiveStepTone(th *Theme, status string) Color {
	switch status {
	case "done":
		return th.Alert[1]
	case "failed":
		return th.Alert[4]
	default:
		return th.Muted
	}
}

func (st *viewState) directiveSteps(c *ui.Context, i int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	wrap := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.5))
	return wrap.Children(func() {
		n := 0
		for j := i + 1; j < d.Block(i).Next; j = d.Block(j).Next {
			b := d.Block(j)
			if b.Kind != parser.List {
				ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Children(func() {
					st.blockRange(c, j, d.Block(j).Next, false, false, base)
				})
				continue
			}
			var items []int
			for k := j + 1; k < d.Block(j).Next; k = d.Block(k).Next {
				items = append(items, k)
			}
			list := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
			list.Children(func() {
				for idx, item := range items {
					n++
					status, skip := directiveStepStatus(d, item)
					tone := directiveStepTone(th, status)
					row := ui.Row(c).AlignItems(ui.Stretch).Gap(th.em(0.75)).AlignSelf(ui.Stretch).MinWidth(0)
					row.Children(func() {
						badgeCol := ui.Column(c).Width(21).Shrink(0).AlignItems(ui.Center)
						badgeCol.Children(func() {
							badge := ui.Box(c).Size(21, 21).Radius(10.5).Background(tone.Alpha(0.06)).Border(1, tone).
								AlignItems(ui.Center).Justify(ui.Center)
							badge.Children(func() {
								ui.Text(c, strconv.Itoa(n)).FontSize(11).FontWeight(600).TextColor(tone).FontFeatures("tnum").Unselectable()
							})
							if idx < len(items)-1 {
								ui.Box(c).Width(1).Grow(1).MinHeight(8).Background(th.Rule).Margin(1, 0, 0, 0)
							}
						})
						body := ui.Column(c).Grow(1).Shrink(1).MinWidth(0)
						if idx < len(items)-1 {
							body.Padding(0, 0, th.em(0.75), 0)
						}
						body.Children(func() { st.directiveItemBlocks(c, item, base, skip) })
					})
				}
			})
		}
	})
}

func (st *viewState) directiveStats(c *ui.Context, i int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	children := st.directiveChildren(i)
	list := -1
	for k, j := range children {
		if d.Block(j).Kind == parser.List {
			list = k
			break
		}
	}
	wrap := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.5))
	return wrap.Children(func() {
		if list < 0 {
			st.directiveBlocks(c, children, base)
			return
		}
		if list > 0 {
			st.directiveBlocks(c, children[:list], base)
		}
		listID := children[list]
		grid := ui.Row(c).Wrap().Gap(th.em(0.75)).AlignItems(ui.Stretch).AlignSelf(ui.Stretch).MinWidth(0)
		grid.Children(func() {
			for item := listID + 1; item < d.Block(listID).Next; item = d.Block(item).Next {
				st.directiveStatTile(c, item, base)
			}
		})
		if list+1 < len(children) {
			st.directiveBlocks(c, children[list+1:], base)
		}
	})
}

func (st *viewState) directiveStatTile(c *ui.Context, item int, base spanStyle) {
	d := st.doc
	th := &st.th
	var firstID int = -1
	var extra []int
	for j := item + 1; j < d.Block(item).Next; j = d.Block(j).Next {
		if firstID < 0 && d.Block(j).Kind == parser.Paragraph {
			firstID = j
			continue
		}
		extra = append(extra, j)
	}
	var from, value, label string
	var delta int64
	hasDelta := false
	if firstID >= 0 {
		text := strings.TrimSpace(parser.PlainText(d.Inlines(firstID)))
		value, label = text, ""
		if at := strings.LastIndex(value, " · "); at >= 0 {
			value, label = value[:at], strings.TrimSpace(value[at+len(" · "):])
		}
		from = ""
		for _, sep := range []string{" → ", " -> "} {
			if at := strings.Index(value, sep); at >= 0 {
				from, value = strings.TrimSpace(value[:at]), value[at+len(sep):]
				break
			}
		}
		value = strings.TrimSpace(value)
		delta, hasDelta = ternStatDelta(from, value)
	}
	tile := ui.Column(c).Basis(max(float32(160), th.em(12))).Grow(1).Shrink(1).MinWidth(0).
		Padding(th.em(0.75), th.em(0.9)).Radius(th.CodeBlockRadius).Background(th.CodeBlockBackground).Border(1, th.CodeBlockBorder)
	tile.Children(func() {
		if firstID >= 0 {
			st.note(tile.ID(), firstID, -1)
			row := ui.Row(c).Wrap().AlignItems(ui.End).Gap(th.em(0.45)).MinWidth(0)
			row.Children(func() {
				if from != "" {
					el := ui.Text(c, from).FontSize(th.em(0.86)).TextColor(th.Muted).Strikethrough()
					st.note(el.ID(), firstID, -1)
				}
				if value != "" {
					el := ui.Text(c, value).FontSize(th.em(1.4)).FontWeight(th.StrongWeight).TextColor(th.Text).FontFeatures("tnum")
					st.note(el.ID(), firstID, -1)
				}
				if hasDelta {
					el := ui.Text(c, ternDeltaText(delta)).FontSize(th.em(0.8)).TextColor(th.Muted).FontFeatures("tnum")
					st.note(el.ID(), firstID, -1)
				}
			})
			if label != "" {
				el := ui.Text(c, label).FontSize(th.em(0.86)).TextColor(th.Muted).Margin(th.em(0.25), 0, 0, 0)
				st.note(el.ID(), firstID, -1)
			}
		}
		if len(extra) > 0 {
			ui.Column(c).Margin(th.em(0.4), 0, 0, 0).MinWidth(0).Children(func() {
				st.directiveBlocks(c, extra, base)
			})
		}
	})
}

func ternLeadingNumber(s string) (float64, string, bool) {
	i := 0
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		i++
	}
	digits := 0
	for i+digits < len(s) && s[i+digits] >= '0' && s[i+digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return 0, "", false
	}
	i += digits
	if i < len(s) && s[i] == ',' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
		return 0, "", false
	}
	if i < len(s) && s[i] == '.' {
		frac := 0
		for i+1+frac < len(s) && s[i+1+frac] >= '0' && s[i+1+frac] <= '9' {
			frac++
		}
		if frac > 0 {
			i += 1 + frac
		}
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, "", false
	}
	return v, s[i:], true
}

func ternStatDelta(before, after string) (int64, bool) {
	from, unit, ok := ternLeadingNumber(strings.TrimSpace(before))
	if !ok {
		return 0, false
	}
	to, toUnit, ok := ternLeadingNumber(strings.TrimSpace(after))
	if !ok || strings.TrimSpace(unit) != strings.TrimSpace(toUnit) || from == 0 {
		return 0, false
	}
	pct := (to - from) / from * 100
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		return 0, false
	}
	pct = math.Floor(pct + 0.5)
	if pct == 0 || pct > float64(math.MaxInt64) || pct < float64(math.MinInt64) {
		return 0, false
	}
	return int64(pct), true
}

func ternDeltaText(pct int64) string {
	if pct < 0 {
		return "\u2212" + strconv.FormatUint(uint64(-(pct+1))+1, 10) + "%"
	}
	return "+" + strconv.FormatInt(pct, 10) + "%"
}

func (st *viewState) directiveTree(c *ui.Context, i int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	children := st.directiveChildren(i)
	list := -1
	for k, j := range children {
		if d.Block(j).Kind == parser.List {
			list = k
			break
		}
	}
	wrap := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.5))
	return wrap.Children(func() {
		if list < 0 {
			st.directiveBlocks(c, children, base)
			return
		}
		if list > 0 {
			st.directiveBlocks(c, children[:list], base)
		}
		st.directiveTreeNodes(c, children[list], base)
		if list+1 < len(children) {
			st.directiveBlocks(c, children[list+1:], base)
		}
	})
}

func (st *viewState) directiveTreeNodes(c *ui.Context, listID int, base spanStyle) {
	d := st.doc
	th := &st.th
	col := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0).Gap(th.em(0.25))
	col.Children(func() {
		for item := listID + 1; item < d.Block(listID).Next; item = d.Block(item).Next {
			st.directiveTreeNode(c, item, base)
		}
	})
}

func (st *viewState) directiveTreeNode(c *ui.Context, item int, base spanStyle) {
	d := st.doc
	th := &st.th
	children := st.directiveChildren(item)
	label := -1
	rest := children
	if len(children) > 0 && d.Block(children[0]).Kind == parser.Paragraph {
		label = children[0]
		rest = children[1:]
	}
	childList := -1
	for k, j := range rest {
		if d.Block(j).Kind == parser.List {
			childList = k
			break
		}
	}
	before := rest
	var after []int
	if childList >= 0 {
		before = rest[:childList]
		after = rest[childList+1:]
	}
	labelText := ""
	if label >= 0 {
		labelText = strings.TrimSpace(parser.PlainText(d.Inlines(label)))
	}
	dir := childList >= 0 || strings.HasSuffix(labelText, "/")
	open := true
	if st.dirTree != nil {
		if v, ok := st.dirTree[d.Block(item).Start]; ok {
			open = v
		}
	}
	node := ui.Column(c).AlignSelf(ui.Stretch).MinWidth(0)
	node.Children(func() {
		if dir {
			row := ui.ButtonBase(c).AlignSelf(ui.Stretch).AlignItems(ui.Center).Justify(ui.Start).
				Gap(th.em(0.45)).Padding(0).Cursor(ui.CursorPointer)
			row.Children(func() {
				ic := ui.Icon(c, chevronIcon).Size(th.em(0.85), th.em(0.85)).TextColor(th.Muted).Shrink(0)
				deg := float32(0)
				if open {
					deg = 90
				}
				ic.TransformOrigin(0.5, 0.5).Rotate(ic.AnimateWith(directiveAnimKey{"tree", d.Block(item).Start}, deg, 150*time.Millisecond, detailsEase))
				ui.Icon(c, directiveFolderIcon).Size(th.em(0.95), th.em(0.95)).TextColor(th.Muted).Shrink(0)
				if label >= 0 {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						st.blockRange(c, label, d.Block(label).Next, false, false, base)
					})
				}
			})
			if row.Clicked() {
				open = !open
				if st.dirTree == nil {
					st.dirTree = map[int]bool{}
				}
				st.dirTree[d.Block(item).Start] = open
				c.Invalidate()
			}
		} else {
			row := ui.Row(c).AlignItems(ui.Center).Gap(th.em(0.45)).PaddingStart(th.em(1.3)).AlignSelf(ui.Stretch).MinWidth(0)
			row.Children(func() {
				ui.Icon(c, directiveFileIcon).Size(th.em(0.95), th.em(0.95)).TextColor(th.Muted).Shrink(0)
				if label >= 0 {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						st.blockRange(c, label, d.Block(label).Next, false, false, base)
					})
				}
			})
		}
		if !dir || open {
			body := ui.Column(c).PaddingStart(38).MinWidth(0).AlignSelf(ui.Stretch).Gap(th.em(0.25))
			body.Children(func() {
				if len(before) > 0 {
					st.directiveBlocks(c, before, base)
				}
				if childList >= 0 {
					ui.Column(c).PaddingStart(th.em(1.3)).MinWidth(0).Children(func() {
						st.directiveTreeNodes(c, rest[childList], base)
					})
				}
				if len(after) > 0 {
					st.directiveBlocks(c, after, base)
				}
			})
		}
	})
}

// trimParaPrefix drops n leading runes from a built paragraph, keeping
// the source marks of what remains so copying still maps to the source.
func trimParaPrefix(p *para, n int) {
	if n <= 0 || p.runes <= 0 {
		return
	}
	if n >= p.runes {
		p.pieces = p.pieces[:0]
		p.marks = p.marks[:0]
		p.objects = p.objects[:0]
		p.runes = 0
		p.text, p.textOK, p.label, p.labelOK = "", false, "", false
		return
	}
	pieces := make([]piece, 0, len(p.pieces))
	left := n
	for _, pc := range p.pieces {
		out := pc
		out.spans = make([]ui.Span, 0, len(pc.spans))
		for _, sp := range pc.spans {
			if left <= 0 {
				out.spans = append(out.spans, sp)
				continue
			}
			c := utf8.RuneCountInString(sp.Text)
			if c <= left {
				left -= c
				continue
			}
			sp.Text = string([]rune(sp.Text)[left:])
			left = 0
			out.spans = append(out.spans, sp)
		}
		if len(out.spans) > 0 {
			pieces = append(pieces, out)
		}
	}
	p.pieces = pieces
	marks := make([]runMark, 0, len(p.marks))
	for _, m := range p.marks {
		if m.rune >= n {
			m.rune -= n
			marks = append(marks, m)
		}
	}
	p.marks = marks
	objects := make([]mathObject, 0, len(p.objects))
	for _, o := range p.objects {
		if o.rune >= n {
			o.rune -= n
			objects = append(objects, o)
		}
	}
	p.objects = objects
	p.runes -= n
	p.text, p.textOK, p.label, p.labelOK = "", false, "", false
}
