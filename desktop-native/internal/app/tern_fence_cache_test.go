package app

import (
	"fmt"
	"testing"
)

func TestTernFenceCacheSharedAndBounded(t *testing.T) {
	src := `{"kind":"bars","title":"Bars","labels":["A","B"],"series":[1,3]}`
	s1, ok1 := ternParseChartCached(src)
	s2, ok2 := ternParseChartCached(src)
	if !ok1 || !ok2 || s1 != s2 {
		t.Fatalf("cache miss on the same source: ok=%v/%v same=%v", ok1, ok2, s1 == s2)
	}
	for i := 0; i < ternChartCache.c.capacity+10; i++ {
		if _, ok := ternParseChartCached(fmt.Sprintf(`{"kind":"line","series":[1,%d]}`, i)); !ok {
			t.Fatalf("chart %d failed", i)
		}
	}
	if n := ternChartCache.size(); n > ternChartCache.c.capacity {
		t.Fatalf("cache grew past its bound: %d > %d", n, ternChartCache.c.capacity)
	}
	if s, ok := ternParseChartCached(src); !ok || s == nil {
		t.Fatal("cache broke after eviction")
	}

	// Failed parses are cached as failures, not re-parsed.
	if _, ok := ternParseChartCached("{not json"); ok {
		t.Fatal("invalid chart parsed")
	}
	m1, ok := ternParseMeshCached("obj", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")
	m2, ok2 := ternParseMeshCached("obj", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")
	if !ok || !ok2 || m1 != m2 {
		t.Fatalf("mesh cache miss: ok=%v/%v same=%v", ok, ok2, m1 == m2)
	}
}
