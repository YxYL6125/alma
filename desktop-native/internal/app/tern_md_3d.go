package app

// OBJ, ASCII STL and ASCII PLY fences: a bounded mesh preview drawn with
// an interactive orbit camera, depth-sorted flat shading and backface
// culling.

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

type ternMesh struct {
	verts  [][3]float32
	faces  [][3]int
	radius float32
}

type tern3DState struct {
	fig        ternFigureState
	yaw, pitch float32
	wireframe  bool
	interacted bool
}

func ternParseMesh(lang, src string) (*ternMesh, bool) {
	if len(src) > 2*1024*1024 || strings.TrimSpace(src) == "" {
		return nil, false
	}
	var m *ternMesh
	var ok bool
	switch strings.ToLower(lang) {
	case "obj":
		m, ok = ternParseOBJ(src)
	case "stl":
		m, ok = ternParseSTL(src)
	case "ply":
		m, ok = ternParsePLY(src)
	case "gltf", "glb":
		m, ok = ternParseGLTF(src)
	case "wrl", "vrml", "x3dv":
		m, ok = ternParseVRML(src)
	case "usda", "usd":
		m, ok = ternParseUSD(src)
	default:
		return nil, false
	}
	if !ok || len(m.verts) == 0 || len(m.faces) == 0 || len(m.verts) > 20000 || len(m.faces) > 40000 {
		return nil, false
	}
	var minV, maxV [3]float32
	for i, v := range m.verts {
		if i == 0 {
			minV, maxV = v, v
			continue
		}
		for k := 0; k < 3; k++ {
			minV[k] = min(minV[k], v[k])
			maxV[k] = max(maxV[k], v[k])
		}
	}
	center := [3]float32{(minV[0] + maxV[0]) / 2, (minV[1] + maxV[1]) / 2, (minV[2] + maxV[2]) / 2}
	var radius float32
	for i := range m.verts {
		for k := 0; k < 3; k++ {
			m.verts[i][k] -= center[k]
		}
		v := m.verts[i]
		radius = max(radius, float32(math.Sqrt(float64(v[0]*v[0]+v[1]*v[1]+v[2]*v[2]))))
	}
	if radius <= 1e-6 {
		return nil, false
	}
	m.radius = radius
	return m, true
}

func ternParseOBJ(src string) (*ternMesh, bool) {
	m := &ternMesh{}
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		switch f[0] {
		case "v":
			if len(f) < 4 {
				continue
			}
			x, e1 := strconv.ParseFloat(f[1], 32)
			y, e2 := strconv.ParseFloat(f[2], 32)
			z, e3 := strconv.ParseFloat(f[3], 32)
			if e1 != nil || e2 != nil || e3 != nil || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(z) || math.IsInf(z, 0) {
				continue
			}
			m.verts = append(m.verts, [3]float32{float32(x), float32(y), float32(z)})
		case "f":
			if len(f) < 4 {
				continue
			}
			var idx []int
			for _, tok := range f[1:] {
				if at := strings.IndexByte(tok, '/'); at >= 0 {
					tok = tok[:at]
				}
				n, err := strconv.Atoi(tok)
				if err != nil || n == 0 {
					continue
				}
				if n < 0 {
					n = len(m.verts) + n + 1
				}
				if n < 1 || n > len(m.verts) {
					continue
				}
				idx = append(idx, n-1)
			}
			for k := 1; k+1 < len(idx); k++ {
				m.faces = append(m.faces, [3]int{idx[0], idx[k], idx[k+1]})
			}
		}
		if len(m.verts) > 20000 || len(m.faces) > 40000 {
			return nil, false
		}
	}
	return m, len(m.verts) > 0 && len(m.faces) > 0
}

func ternParseSTL(src string) (*ternMesh, bool) {
	if strings.ContainsRune(src, 0) {
		return nil, false
	}
	lower := strings.ToLower(src)
	if !strings.Contains(lower, "solid") || !strings.Contains(lower, "facet") {
		return nil, false
	}
	m := &ternMesh{}
	seen := map[[3]int64]int{}
	addVertex := func(x, y, z float64) int {
		key := [3]int64{int64(math.Round(x * 1e5)), int64(math.Round(y * 1e5)), int64(math.Round(z * 1e5))}
		if i, ok := seen[key]; ok {
			return i
		}
		i := len(m.verts)
		m.verts = append(m.verts, [3]float32{float32(x), float32(y), float32(z)})
		seen[key] = i
		return i
	}
	var tri []int
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 4 && strings.EqualFold(f[0], "vertex") {
			x, e1 := strconv.ParseFloat(f[1], 64)
			y, e2 := strconv.ParseFloat(f[2], 64)
			z, e3 := strconv.ParseFloat(f[3], 64)
			if e1 != nil || e2 != nil || e3 != nil || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(z) || math.IsInf(z, 0) {
				return nil, false
			}
			tri = append(tri, addVertex(x, y, z))
			if len(tri) == 3 {
				m.faces = append(m.faces, [3]int{tri[0], tri[1], tri[2]})
				tri = tri[:0]
			}
		}
		if len(m.verts) > 20000 || len(m.faces) > 40000 {
			return nil, false
		}
	}
	return m, len(m.verts) > 0 && len(m.faces) > 0
}

func ternParsePLY(src string) (*ternMesh, bool) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "ply" {
		return nil, false
	}
	ascii, nv, nf, headerEnd := false, 0, 0, -1
	inFace := false
	for i, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case t == "format ascii 1.0":
			ascii = true
		case strings.HasPrefix(t, "format "):
			return nil, false
		case strings.HasPrefix(t, "element vertex "):
			nv, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(t, "element vertex ")))
			inFace = false
		case strings.HasPrefix(t, "element face "):
			nf, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(t, "element face ")))
			inFace = true
		case strings.HasPrefix(t, "element "):
			inFace = false
		case strings.HasPrefix(t, "property ") && inFace:
			if !strings.Contains(t, "vertex_indices") && !strings.Contains(t, "vertex_index") {
				return nil, false
			}
		case t == "end_header":
			headerEnd = i
		}
		if headerEnd >= 0 {
			break
		}
	}
	if !ascii || headerEnd < 0 || nv <= 0 || nf <= 0 || nv > 20000 || nf > 40000 || headerEnd+nv+nf >= len(lines) {
		return nil, false
	}
	m := &ternMesh{}
	for i := 0; i < nv; i++ {
		f := strings.Fields(lines[headerEnd+1+i])
		if len(f) < 3 {
			return nil, false
		}
		x, e1 := strconv.ParseFloat(f[0], 32)
		y, e2 := strconv.ParseFloat(f[1], 32)
		z, e3 := strconv.ParseFloat(f[2], 32)
		if e1 != nil || e2 != nil || e3 != nil || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(z) || math.IsInf(z, 0) {
			return nil, false
		}
		m.verts = append(m.verts, [3]float32{float32(x), float32(y), float32(z)})
	}
	for i := 0; i < nf; i++ {
		f := strings.Fields(lines[headerEnd+1+nv+i])
		if len(f) < 4 {
			return nil, false
		}
		count, err := strconv.Atoi(f[0])
		if err != nil || count < 3 || len(f) < 1+count {
			return nil, false
		}
		var idx []int
		for k := 0; k < count; k++ {
			n, err := strconv.Atoi(f[1+k])
			if err != nil || n < 0 || n >= nv {
				return nil, false
			}
			idx = append(idx, n)
		}
		for k := 1; k+1 < len(idx); k++ {
			m.faces = append(m.faces, [3]int{idx[0], idx[k], idx[k+1]})
		}
	}
	return m, true
}

func (a *App) tern3DBlock(p *theme.Palette, lang string, fallback func(c *ui.Context, b *markdown.CodeBlockView)) func(c *ui.Context, b *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		m, ok := ternParseMeshCached(lang, b.Code())
		if !ok {
			ternFallbackCode(c, b, fallback)
			return
		}
		box := ternFigureFrame(c, p)
		st := ui.Local(box, "tern-3d-"+lang, func() tern3DState {
			return tern3DState{fig: *newTernFigureState(), yaw: -0.65, pitch: 0.42}
		})
		box.Children(func() {
			stats := strconv.Itoa(len(m.verts)) + "v · " + strconv.Itoa(len(m.faces)) + "f"
			head := ternFigureHeaderTagged(c, p, strings.ToUpper(lang)+" model", stats)
			head.Children(func() {
				prev, src := ternSegSwitch(c, p, "Preview", "Source", st.fig.source)
				if prev && st.fig.source {
					st.fig.source = false
					c.Invalidate()
				}
				if src && !st.fig.source {
					st.fig.source = true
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
			stage := ui.Box(c).AlignSelf(ui.Stretch).MinWidth(0).Height(290).Clip()
			stage.Children(func() {
				canvas := ternFigureCanvas(c, p, "3D model", 290)
				azZoomInput(canvas, &st.fig.zoom, 0.5, 3, 0.1, true)
				if dx, dy, ok := canvas.Dragged(); ok {
					st.yaw += dx * 0.012
					st.pitch = max(float32(-1.45), min(float32(1.45), st.pitch+dy*0.012))
					st.interacted = true
				}
				if canvas.Pressed() {
					canvas.Cursor(ui.CursorGrabbing)
				}
				canvas.Draw(func(pt *ui.Painter, r ui.Rect) {
					ternPaintMesh(pt, r, p, m, st.yaw, st.pitch, st.fig.zoom, st.wireframe)
				})
				if !st.interacted {
					ui.Box(c).Absolute().Bottom(10).Left(10).Padding(3, 8).Radius(6).
						Background(p.Popover.Alpha(0.86)).Border(1, p.Border.Alpha(0.75)).IgnoreInput(true).Children(func() {
						ui.Text(c, "Drag to orbit · Scroll to zoom").FontSize(10.5).TextColor(p.MutedForeground).Unselectable()
					})
				}
				ternFloatingHUD(c, p).Children(func() {
					if ternHeaderButton(c, p, ternIcWire, "Wireframe", st.wireframe, false) {
						st.wireframe = !st.wireframe
						c.Invalidate()
					}
					if ternHeaderButton(c, p, ternIcReset, "Reset View", false, false) {
						st.yaw, st.pitch, st.fig.zoom = -0.65, 0.42, 1
						c.Invalidate()
					}
				})
			})
		})
	}
}

func ternPaintMesh(pt *ui.Painter, r ui.Rect, p *theme.Palette, m *ternMesh, yaw, pitch, zoom float32, wireframe bool) {
	cy, sy := float32(math.Cos(float64(yaw))), float32(math.Sin(float64(yaw)))
	cp, sp := float32(math.Cos(float64(pitch))), float32(math.Sin(float64(pitch)))
	rot := make([][3]float32, len(m.verts))
	for i, v := range m.verts {
		x1 := v[0]*cy + v[2]*sy
		z1 := -v[0]*sy + v[2]*cy
		y2 := v[1]*cp - z1*sp
		z2 := v[1]*sp + z1*cp
		rot[i] = [3]float32{x1, y2, z2}
	}
	type face struct {
		i    [3]int
		z    float32
		norm [3]float32
		vis  bool
	}
	faces := make([]face, 0, len(m.faces))
	for _, f := range m.faces {
		if f[0] < 0 || f[1] < 0 || f[2] < 0 || f[0] >= len(rot) || f[1] >= len(rot) || f[2] >= len(rot) {
			continue
		}
		a, b, c := rot[f[0]], rot[f[1]], rot[f[2]]
		u := [3]float32{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
		v := [3]float32{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
		n := [3]float32{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
		l := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])))
		if l > 1e-8 {
			n[0], n[1], n[2] = n[0]/l, n[1]/l, n[2]/l
		}
		faces = append(faces, face{i: f, z: (a[2] + b[2] + c[2]) / 3, norm: n, vis: n[2] > 0})
	}
	if len(faces) == 0 {
		return
	}
	anyVis := false
	for _, f := range faces {
		anyVis = anyVis || f.vis
	}
	out := faces[:0]
	for _, f := range faces {
		if f.vis || !anyVis {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].z < out[j].z })
	// Normalize by m.radius so models at any coordinate scale fit the stage.
	rad := max(m.radius, float32(1e-4))
	scale := min(r.W, r.H) * 0.38 * zoom / rad
	cx, cy2 := r.X+r.W/2, r.Y+r.H*0.47

	// Soft studio ground shadow underneath the mesh.
	shW := min(r.W*0.5, min(r.W, r.H)*0.42*zoom)
	shH := shW * 0.22
	shRect := ui.Rect{X: cx - shW/2, Y: cy2 + min(r.W, r.H)*0.33*zoom, W: shW, H: shH}
	shCol := ui.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		shCol = ui.RGBA(0, 0, 0, 0.32)
	}
	pt.FillRadialGradient(shRect, ui.RadialGradient{
		Center: ui.Point{X: 0.5, Y: 0.5},
		Radius: shW * 0.5,
		Stops:  []ui.GradientStop{{Color: shCol, At: 0}, {Color: shCol.Alpha(0), At: 1}},
	}, shH/2)

	base := ternSeriesColors(p)[0]
	rimCol := ternSeriesColors(p)[2]
	key := [3]float32{-0.38, 0.62, 0.69}
	rim := [3]float32{0.62, -0.22, 0.75}
	half := [3]float32{-0.19, 0.31, 0.93}
	edgeAlpha := float32(0.14)
	if wireframe {
		edgeAlpha = 0.55
	}
	edge := p.Foreground.Alpha(edgeAlpha)
	for _, f := range out {
		var pts [3][2]float32
		for k, vi := range f.i {
			pts[k] = [2]float32{cx + rot[vi][0]*scale, cy2 - rot[vi][1]*scale}
		}
		var path ui.Path
		path.MoveTo(pts[0][0], pts[0][1]).LineTo(pts[1][0], pts[1][1]).LineTo(pts[2][0], pts[2][1]).Close()
		if !wireframe {
			nd := f.norm
			if !f.vis {
				nd = [3]float32{-nd[0], -nd[1], -nd[2]}
			}
			diff := max(float32(0), nd[0]*key[0]+nd[1]*key[1]+nd[2]*key[2])
			rimL := max(float32(0), nd[0]*rim[0]+nd[1]*rim[1]+nd[2]*rim[2])
			spec := float32(math.Pow(float64(max(float32(0), nd[0]*half[0]+nd[1]*half[1]+nd[2]*half[2])), 14))
			col := base.Mix(p.Card, 0.32*(1-diff)).Mix(rimCol, 0.14*rimL)
			if spec > 0.02 {
				col = col.Mix(ui.Hex("#ffffff"), min(float32(0.32), spec*0.35))
			}
			pt.FillPath(&path, col)
		} else {
			pt.FillPath(&path, base.Alpha(0.08))
		}
		pt.Line(pts[0][0], pts[0][1], pts[1][0], pts[1][1], 0.85, edge)
		pt.Line(pts[1][0], pts[1][1], pts[2][0], pts[2][1], 0.85, edge)
		pt.Line(pts[2][0], pts[2][1], pts[0][0], pts[0][1], 0.85, edge)
	}
}
