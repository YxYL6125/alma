package app

// Per-frame Tern fence parses, cached by source. An immediate-mode view
// rebuilds every visible block on every frame, so an unchanged chart, DOT
// graph, TikZ picture, mesh file or diff must parse once, not once a frame.

import "sync"

// ternSourceCache is a bounded, goroutine-safe cache from a fence's source
// (or (lang, source) pair) to its parsed result. It wraps ternLRU.
type ternSourceCache[K comparable, V any] struct {
	mu sync.Mutex
	c  *ternLRU[K, V]
}

func newTernSourceCache[K comparable, V any](capacity int) *ternSourceCache[K, V] {
	return &ternSourceCache[K, V]{c: newTernLRU[K, V](capacity, nil)}
}

// cached returns key's value, calling parse once on a miss. Failed parses
// are cached too: the same source stays invalid without re-parsing. parse
// runs outside the lock so a slow parse never blocks other blocks' hits.
func (s *ternSourceCache[K, V]) cached(key K, parse func() V) V {
	s.mu.Lock()
	v, ok := s.c.get(key)
	s.mu.Unlock()
	if ok {
		return v
	}
	v = parse()
	s.mu.Lock()
	s.c.put(key, v)
	s.mu.Unlock()
	return v
}

func (s *ternSourceCache[K, V]) size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.len()
}

type ternChartCacheVal struct {
	spec *ternChartSpec
	ok   bool
}

var ternChartCache = newTernSourceCache[string, ternChartCacheVal](64)

func ternParseChartCached(src string) (*ternChartSpec, bool) {
	v := ternChartCache.cached(src, func() ternChartCacheVal {
		spec, ok := ternParseChart(src)
		return ternChartCacheVal{spec, ok}
	})
	return v.spec, v.ok
}

type ternMeshKey struct{ lang, src string }

type ternMeshCacheVal struct {
	m  *ternMesh
	ok bool
}

var ternMeshCache = newTernSourceCache[ternMeshKey, ternMeshCacheVal](16)

func ternParseMeshCached(lang, src string) (*ternMesh, bool) {
	v := ternMeshCache.cached(ternMeshKey{lang, src}, func() ternMeshCacheVal {
		m, ok := ternParseMesh(lang, src)
		return ternMeshCacheVal{m, ok}
	})
	return v.m, v.ok
}

type ternDotCacheVal struct {
	mer string
	ok  bool
}

var ternDotCache = newTernSourceCache[string, ternDotCacheVal](32)

func ternDotMermaidCached(source string) (string, bool) {
	v := ternDotCache.cached(source, func() ternDotCacheVal {
		mer, ok := ternDotToMermaid(source)
		return ternDotCacheVal{mer, ok}
	})
	return v.mer, v.ok
}

type ternTikzCacheVal struct {
	svg string
	ok  bool
}

var ternTikzCache = newTernSourceCache[string, ternTikzCacheVal](32)

// ternTikzRenderCached caches the SVG markup ternTikzRender builds; the
// parsed *ui.SVG is cached separately by ternCachedSVG.
func ternTikzRenderCached(src string) (string, bool) {
	v := ternTikzCache.cached(src, func() ternTikzCacheVal {
		svg, ok := ternTikzRender(src)
		return ternTikzCacheVal{svg, ok}
	})
	return v.svg, v.ok
}

type ternDiffKey struct{ info, text string }

type ternDiffCacheVal struct{ files []ternDiffFile }

var ternDiffCache = newTernSourceCache[ternDiffKey, ternDiffCacheVal](16)

// ternParseDiffCached returns a shared, read-only []ternDiffFile: callers
// must not modify it.
func ternParseDiffCached(info, text string) []ternDiffFile {
	return ternDiffCache.cached(ternDiffKey{info, text}, func() ternDiffCacheVal {
		return ternDiffCacheVal{ternParseDiff(info, text)}
	}).files
}
