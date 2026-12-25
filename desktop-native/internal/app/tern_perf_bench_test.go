package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func ternBenchMermaidFlowchart() string {
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	for i := 0; i < 24; i++ {
		fmt.Fprintf(&sb, "  N%d[\"Service Node %d\"] --> N%d[\"Service Node %d\"]\n", i, i, i+1, i+1)
	}
	return sb.String()
}

func ternBenchDiffPair() (string, string) {
	var oldB, newB strings.Builder
	for i := 0; i < 1200; i++ {
		if i == 300 || i == 750 || i == 1100 {
			fmt.Fprintf(&oldB, "func handler_%d() error { return errLegacy }\n", i)
			fmt.Fprintf(&newB, "func handler_%d() error { return handleFast(%d) }\n", i, i)
			continue
		}
		fmt.Fprintf(&oldB, "func handler_%d() int { return %d * 2 }\n", i, i)
		fmt.Fprintf(&newB, "func handler_%d() int { return %d * 2 }\n", i, i)
	}
	return oldB.String(), newB.String()
}

// TestTernPerfGateControl verifies our benchmark gate fails on planted broken output.
func TestTernPerfGateControl(t *testing.T) {
	oldS, newS := ternBenchDiffPair()
	lines := msgLineDiff(oldS, newS)
	if os.Getenv("TERN_GATE_PLANT_FAIL") == "1" {
		lines = nil
	}
	adds, dels := 0, 0
	for _, l := range lines {
		switch l.op {
		case '+':
			adds++
		case '-':
			dels++
		}
	}
	if adds != 3 || dels != 3 || len(lines) != 1204 {
		t.Fatalf("diff gate mismatch: got len=%d (+%d/-%d), want len=1204 (+3/-3)", len(lines), adds, dels)
	}
}

// BenchmarkTernTarget_MermaidClosedCold measures cold closed-block Mermaid layout
// (what a user waits on when a fresh Mermaid diagram finishes streaming).
func BenchmarkTernTarget_MermaidClosedCold(b *testing.B) {
	a := New()
	base := ternBenchMermaidFlowchart()
	col := merPalette(paletteDark)
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		code := fmt.Sprintf("%s  N24 --> End%d[\"Done %d\"]\n", base, i, i)
		d, ok := a.m2MerParse(code, col, false)
		if !ok || d == nil || d.w <= 0 || d.h <= 0 {
			b.Fatalf("mermaid layout failed at %d", i)
		}
	}
}

// BenchmarkTernTarget_LineDiff1200 measures line diffing on a 1,200-line file with 3 edits.
func BenchmarkTernTarget_LineDiff1200(b *testing.B) {
	oldS, newS := ternBenchDiffPair()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		lines := msgLineDiff(oldS, newS)
		if len(lines) != 1204 {
			b.Fatalf("unexpected diff len: %d", len(lines))
		}
	}
}

// BenchmarkTernTarget_MathColdEvict measures cold TeX math layout under cache pressure (>512 unique formulas).
func BenchmarkTernTarget_MathColdEvict(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		tex := fmt.Sprintf(`\frac{\sum_{k=1}^{%d} x_k^2}{\sqrt{1 + \alpha_{%d}}}`, (i%2048)+1, i)
		box, ok := mathLayout(tex, 15, true)
		if !ok || box == nil || box.w <= 0 {
			b.Fatalf("math layout failed for %s", tex)
		}
	}
}
