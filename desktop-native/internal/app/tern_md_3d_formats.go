package app

// The remaining 3D model fences Tern draws besides OBJ/STL/PLY:
//
//   - gltf / glb: glTF 2.0 JSON and binary, data: buffers, node TRS or
//     matrix transforms, triangle/strip/fan primitives.
//   - wrl / vrml / x3dv: VRML97 and X3D ClassicVRML scenes, a practical
//     subset (Transform, groups, Shape with IndexedFaceSet and the standard
//     geometry primitives).
//   - usda / usd: USD ASCII layers, a practical subset (Mesh prims with
//     faceVertexCounts/Indices/points and xformOp transforms).
//
// Each is a bounded subset: anything outside it fails closed, so the fence
// falls back to its source code block.

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// ternMat4 is a row-major 4x4 matrix acting on column vectors: p' = M·p.
type ternMat4 [16]float64

func ternMatI() ternMat4 {
	return ternMat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func ternMatMul(a, b ternMat4) ternMat4 {
	var o ternMat4
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			o[r*4+c] = a[r*4]*b[c] + a[r*4+1]*b[4+c] + a[r*4+2]*b[8+c] + a[r*4+3]*b[12+c]
		}
	}
	return o
}

func ternMatPoint(m ternMat4, x, y, z float64) (float64, float64, float64) {
	return m[0]*x + m[1]*y + m[2]*z + m[3],
		m[4]*x + m[5]*y + m[6]*z + m[7],
		m[8]*x + m[9]*y + m[10]*z + m[11]
}

func ternMatTranslate(x, y, z float64) ternMat4 {
	m := ternMatI()
	m[3], m[7], m[11] = x, y, z
	return m
}

func ternMatScale(x, y, z float64) ternMat4 {
	m := ternMatI()
	m[0], m[5], m[10] = x, y, z
	return m
}

func ternMatRotX(a float64) ternMat4 {
	c, s := math.Cos(a), math.Sin(a)
	return ternMat4{1, 0, 0, 0, 0, c, -s, 0, 0, s, c, 0, 0, 0, 0, 1}
}

func ternMatRotY(a float64) ternMat4 {
	c, s := math.Cos(a), math.Sin(a)
	return ternMat4{c, 0, s, 0, 0, 1, 0, 0, -s, 0, c, 0, 0, 0, 0, 1}
}

func ternMatRotZ(a float64) ternMat4 {
	c, s := math.Cos(a), math.Sin(a)
	return ternMat4{c, -s, 0, 0, s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func ternMatRotAxis(ax, ay, az, angle float64) ternMat4 {
	l := math.Sqrt(ax*ax + ay*ay + az*az)
	if l < 1e-12 || angle == 0 {
		return ternMatI()
	}
	x, y, z := ax/l, ay/l, az/l
	c, s, t := math.Cos(angle), math.Sin(angle), 1-math.Cos(angle)
	return ternMat4{
		t*x*x + c, t*x*y - s*z, t*x*z + s*y, 0,
		t*x*y + s*z, t*y*y + c, t*y*z - s*x, 0,
		t*x*z - s*y, t*y*z + s*x, t*z*z + c, 0,
		0, 0, 0, 1,
	}
}

func ternMatRotQuat(x, y, z, w float64) ternMat4 {
	l := math.Sqrt(x*x + y*y + z*z + w*w)
	if l < 1e-12 {
		return ternMatI()
	}
	x, y, z, w = x/l, y/l, z/l, w/l
	return ternMat4{
		1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w), 0,
		2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w), 0,
		2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y), 0,
		0, 0, 0, 1,
	}
}

func ternMatTranspose(m ternMat4) ternMat4 {
	var o ternMat4
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			o[r*4+c] = m[c*4+r]
		}
	}
	return o
}

// ternMatInvAffine inverts an affine matrix (rotation/scale + translation);
// singular matrices come back unchanged.
func ternMatInvAffine(m ternMat4) ternMat4 {
	a, b, c := m[0], m[1], m[2]
	d, e, f := m[4], m[5], m[6]
	g, h, i := m[8], m[9], m[10]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	if math.Abs(det) < 1e-12 {
		return m
	}
	id := 1 / det
	inv := ternMat4{
		(e*i - f*h) * id, (c*h - b*i) * id, (b*f - c*e) * id, 0,
		(f*g - d*i) * id, (a*i - c*g) * id, (c*d - a*f) * id, 0,
		(d*h - e*g) * id, (b*g - a*h) * id, (a*e - b*d) * id, 0,
		0, 0, 0, 1,
	}
	tx, ty, tz := m[3], m[7], m[11]
	inv[3] = -(inv[0]*tx + inv[1]*ty + inv[2]*tz)
	inv[7] = -(inv[4]*tx + inv[5]*ty + inv[6]*tz)
	inv[11] = -(inv[8]*tx + inv[9]*ty + inv[10]*tz)
	return inv
}

// ---- glTF 2.0 ----

type gltfDoc struct {
	Scene       *int             `json:"scene"`
	Scenes      []gltfScene      `json:"scenes"`
	Nodes       []gltfNode       `json:"nodes"`
	Meshes      []gltfMesh       `json:"meshes"`
	Accessors   []gltfAccessor   `json:"accessors"`
	BufferViews []gltfBufferView `json:"bufferViews"`
	Buffers     []gltfBuffer     `json:"buffers"`
}

type gltfScene struct {
	Nodes []int `json:"nodes"`
}

type gltfNode struct {
	Mesh        *int      `json:"mesh"`
	Children    []int     `json:"children"`
	Matrix      []float64 `json:"matrix"`
	Translation []float64 `json:"translation"`
	Rotation    []float64 `json:"rotation"`
	Scale       []float64 `json:"scale"`
}

type gltfMesh struct {
	Primitives []gltfPrimitive `json:"primitives"`
}

type gltfPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices"`
	Mode       *int           `json:"mode"`
}

type gltfAccessor struct {
	BufferView    *int        `json:"bufferView"`
	ByteOffset    int         `json:"byteOffset"`
	ComponentType int         `json:"componentType"`
	Count         int         `json:"count"`
	Type          string      `json:"type"`
	Normalized    bool        `json:"normalized"`
	Sparse        *gltfSparse `json:"sparse"`
}

type gltfSparse struct {
	Count   int `json:"count"`
	Indices struct {
		BufferView    int `json:"bufferView"`
		ByteOffset    int `json:"byteOffset"`
		ComponentType int `json:"componentType"`
	} `json:"indices"`
	Values struct {
		BufferView int `json:"bufferView"`
		ByteOffset int `json:"byteOffset"`
	} `json:"values"`
}

type gltfBufferView struct {
	Buffer     int  `json:"buffer"`
	ByteOffset int  `json:"byteOffset"`
	ByteLength int  `json:"byteLength"`
	ByteStride *int `json:"byteStride"`
}

type gltfBuffer struct {
	URI        string `json:"uri"`
	ByteLength int    `json:"byteLength"`
}

func gltfCompSize(ct int) int {
	switch ct {
	case 5120, 5121:
		return 1
	case 5122, 5123:
		return 2
	case 5125, 5126:
		return 4
	}
	return 0
}

func gltfComps(t string) int {
	switch t {
	case "SCALAR":
		return 1
	case "VEC2":
		return 2
	case "VEC3":
		return 3
	case "VEC4", "MAT2":
		return 4
	case "MAT3":
		return 9
	case "MAT4":
		return 16
	}
	return 0
}

func gltfComp(b []byte, ct int, norm bool) float64 {
	var v float64
	switch ct {
	case 5120:
		v = float64(int8(b[0]))
		if norm && v < -1 {
			v = -1
		}
		if norm {
			v /= 127
		}
	case 5121:
		v = float64(b[0])
		if norm {
			v /= 255
		}
	case 5122:
		v = float64(int16(binary.LittleEndian.Uint16(b)))
		if norm && v < -1 {
			v = -1
		}
		if norm {
			v /= 32767
		}
	case 5123:
		v = float64(binary.LittleEndian.Uint16(b))
		if norm {
			v /= 65535
		}
	case 5125:
		v = float64(binary.LittleEndian.Uint32(b))
		if norm {
			v /= 4294967295
		}
	case 5126:
		v = float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	}
	return v
}

func gltfViewBytes(g *gltfDoc, bufs [][]byte, vi, off, length int) ([]byte, bool) {
	if vi < 0 || vi >= len(g.BufferViews) {
		return nil, false
	}
	bv := g.BufferViews[vi]
	if bv.Buffer < 0 || bv.Buffer >= len(bufs) || bufs[bv.Buffer] == nil {
		return nil, false
	}
	buf := bufs[bv.Buffer]
	start := bv.ByteOffset + off
	if start < 0 || length < 0 || start+length > len(buf) {
		return nil, false
	}
	return buf[start : start+length], true
}

func gltfReadAccessor(g *gltfDoc, bufs [][]byte, idx int) ([]float64, int, bool) {
	if idx < 0 || idx >= len(g.Accessors) {
		return nil, 0, false
	}
	a := g.Accessors[idx]
	comps := gltfComps(a.Type)
	size := gltfCompSize(a.ComponentType)
	if comps == 0 || size == 0 || a.Count < 0 || a.Count > 200000 {
		return nil, 0, false
	}
	vals := make([]float64, a.Count*comps)
	if a.BufferView != nil {
		if *a.BufferView < 0 || *a.BufferView >= len(g.BufferViews) {
			return nil, 0, false
		}
		bv := g.BufferViews[*a.BufferView]
		if bv.Buffer < 0 || bv.Buffer >= len(bufs) || bufs[bv.Buffer] == nil {
			return nil, 0, false
		}
		buf := bufs[bv.Buffer]
		stride := size * comps
		if bv.ByteStride != nil && *bv.ByteStride > 0 {
			stride = *bv.ByteStride
		}
		base := bv.ByteOffset + a.ByteOffset
		if stride < size*comps || base < 0 || (a.Count > 0 && base+(a.Count-1)*stride+size*comps > len(buf)) {
			return nil, 0, false
		}
		for i := 0; i < a.Count; i++ {
			for c := 0; c < comps; c++ {
				vals[i*comps+c] = gltfComp(buf[base+i*stride+c*size:], a.ComponentType, a.Normalized)
			}
		}
	}
	if a.Sparse != nil && a.Sparse.Count > 0 {
		sp := a.Sparse
		isize := gltfCompSize(sp.Indices.ComponentType)
		if isize == 0 || sp.Count < 0 || sp.Count > a.Count {
			return nil, 0, false
		}
		ib, ok := gltfViewBytes(g, bufs, sp.Indices.BufferView, sp.Indices.ByteOffset, sp.Count*isize)
		if !ok {
			return nil, 0, false
		}
		vb, ok := gltfViewBytes(g, bufs, sp.Values.BufferView, sp.Values.ByteOffset, sp.Count*comps*size)
		if !ok {
			return nil, 0, false
		}
		for k := 0; k < sp.Count; k++ {
			at := int(gltfComp(ib[k*isize:], sp.Indices.ComponentType, false))
			if at < 0 || at >= a.Count {
				return nil, 0, false
			}
			for c := 0; c < comps; c++ {
				vals[at*comps+c] = gltfComp(vb[(k*comps+c)*size:], a.ComponentType, a.Normalized)
			}
		}
	}
	return vals, comps, true
}

func gltfBuffers(g *gltfDoc, bin []byte) ([][]byte, bool) {
	out := make([][]byte, len(g.Buffers))
	for i, b := range g.Buffers {
		if b.URI == "" {
			if i == 0 && len(bin) > 0 {
				out[i] = bin
				continue
			}
			return nil, false
		}
		if strings.HasPrefix(b.URI, "data:") {
			comma := strings.IndexByte(b.URI, ',')
			if comma < 0 || !strings.Contains(b.URI[:comma], ";base64") {
				return nil, false
			}
			raw, err := base64.StdEncoding.DecodeString(b.URI[comma+1:])
			if err != nil {
				return nil, false
			}
			out[i] = raw
			continue
		}
		return nil, false // external buffers are never fetched
	}
	return out, true
}

func gltfNodeMatrix(n *gltfNode) ternMat4 {
	if len(n.Matrix) == 16 {
		var m ternMat4
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				m[r*4+c] = n.Matrix[c*4+r] // glTF stores column-major
			}
		}
		return m
	}
	t := n.Translation
	if len(t) != 3 {
		t = []float64{0, 0, 0}
	}
	s := n.Scale
	if len(s) != 3 {
		s = []float64{1, 1, 1}
	}
	q := n.Rotation
	if len(q) != 4 {
		q = []float64{0, 0, 0, 1}
	}
	m := ternMatMul(ternMatTranslate(t[0], t[1], t[2]), ternMatRotQuat(q[0], q[1], q[2], q[3]))
	return ternMatMul(m, ternMatScale(s[0], s[1], s[2]))
}

func gltfAddMesh(g *gltfDoc, bufs [][]byte, m *ternMesh, mi int, world ternMat4) bool {
	mesh := &g.Meshes[mi]
	for _, prim := range mesh.Primitives {
		mode := 4
		if prim.Mode != nil {
			mode = *prim.Mode
		}
		if mode != 4 && mode != 5 && mode != 6 {
			continue
		}
		posIdx, ok := prim.Attributes["POSITION"]
		if !ok {
			continue
		}
		pos, comps, ok := gltfReadAccessor(g, bufs, posIdx)
		if !ok {
			return false
		}
		if comps != 3 {
			continue
		}
		nv := len(pos) / 3
		if nv == 0 || len(m.verts)+nv > 20000 {
			return false
		}
		var idx []int
		if prim.Indices != nil {
			iv, ic, ok := gltfReadAccessor(g, bufs, *prim.Indices)
			if !ok {
				return false
			}
			if ic != 1 {
				continue
			}
			idx = make([]int, len(iv))
			for i, v := range iv {
				idx[i] = int(math.Round(v))
			}
		} else {
			idx = make([]int, nv)
			for i := range idx {
				idx[i] = i
			}
		}
		base := len(m.verts)
		for i := 0; i < nv; i++ {
			x, y, z := ternMatPoint(world, pos[i*3], pos[i*3+1], pos[i*3+2])
			m.verts = append(m.verts, [3]float32{float32(x), float32(y), float32(z)})
		}
		add := func(a, b, c int) bool {
			if a < 0 || b < 0 || c < 0 || a >= nv || b >= nv || c >= nv {
				return true
			}
			if len(m.faces) >= 40000 {
				return false
			}
			m.faces = append(m.faces, [3]int{base + a, base + b, base + c})
			return true
		}
		switch mode {
		case 4:
			for i := 0; i+2 < len(idx); i += 3 {
				if !add(idx[i], idx[i+1], idx[i+2]) {
					return false
				}
			}
		case 5:
			for i := 0; i+2 < len(idx); i++ {
				if i%2 == 0 {
					if !add(idx[i], idx[i+1], idx[i+2]) {
						return false
					}
				} else if !add(idx[i+1], idx[i], idx[i+2]) {
					return false
				}
			}
		case 6:
			for i := 1; i+1 < len(idx); i++ {
				if !add(idx[0], idx[i], idx[i+1]) {
					return false
				}
			}
		}
	}
	return true
}

func ternParseGLTF(src string) (*ternMesh, bool) {
	raw := []byte(src)
	var jsonBytes, bin []byte
	if len(raw) >= 12 && string(raw[:4]) == "glTF" {
		if binary.LittleEndian.Uint32(raw[4:8]) != 2 {
			return nil, false
		}
		end := int(binary.LittleEndian.Uint32(raw[8:12]))
		if end < 12 || end > len(raw) {
			end = len(raw)
		}
		for off := 12; off+8 <= end; {
			clen := int(binary.LittleEndian.Uint32(raw[off : off+4]))
			ctype := binary.LittleEndian.Uint32(raw[off+4 : off+8])
			off += 8
			if clen < 0 || off+clen > len(raw) {
				return nil, false
			}
			switch ctype {
			case 0x4E4F534A:
				jsonBytes = raw[off : off+clen]
			case 0x004E4942:
				bin = raw[off : off+clen]
			}
			off += clen
			if pad := (4 - clen%4) % 4; off+pad <= len(raw) {
				off += pad
			}
		}
	} else {
		if len(raw) == 0 || len(raw) > 2*1024*1024 {
			return nil, false
		}
		jsonBytes = raw
	}
	if len(jsonBytes) == 0 || len(jsonBytes) > 2*1024*1024 {
		return nil, false
	}
	var g gltfDoc
	if err := json.Unmarshal(jsonBytes, &g); err != nil {
		return nil, false
	}
	if len(g.Meshes) == 0 || len(g.Nodes) == 0 {
		return nil, false
	}
	bufs, ok := gltfBuffers(&g, bin)
	if !ok {
		return nil, false
	}
	m := &ternMesh{}
	var walk func(ni int, parent ternMat4, depth int) bool
	walk = func(ni int, parent ternMat4, depth int) bool {
		if ni < 0 || ni >= len(g.Nodes) || depth > 64 {
			return true
		}
		n := &g.Nodes[ni]
		world := ternMatMul(parent, gltfNodeMatrix(n))
		if n.Mesh != nil && *n.Mesh >= 0 && *n.Mesh < len(g.Meshes) {
			if !gltfAddMesh(&g, bufs, m, *n.Mesh, world) {
				return false
			}
		}
		for _, ch := range n.Children {
			if !walk(ch, world, depth+1) {
				return false
			}
		}
		return true
	}
	var roots []int
	if g.Scene != nil && *g.Scene >= 0 && *g.Scene < len(g.Scenes) {
		roots = g.Scenes[*g.Scene].Nodes
	} else if len(g.Scenes) > 0 {
		roots = g.Scenes[0].Nodes
	} else {
		child := make([]bool, len(g.Nodes))
		for _, n := range g.Nodes {
			for _, c := range n.Children {
				if c >= 0 && c < len(child) {
					child[c] = true
				}
			}
		}
		for i := range g.Nodes {
			if !child[i] {
				roots = append(roots, i)
			}
		}
	}
	for _, r := range roots {
		if !walk(r, ternMatI(), 0) {
			return nil, false
		}
	}
	return m, len(m.verts) > 0 && len(m.faces) > 0
}

// ---- VRML97 / X3D ClassicVRML ----

type vrmlTok struct {
	kind byte // 'w' word, 's' string, 'p' punct, 'e' eof
	text string
}

func vrmlLex(src string) []vrmlTok {
	var out []vrmlTok
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"':
			i++
			var sb strings.Builder
			for i < len(src) && src[i] != '"' {
				if src[i] == '\\' && i+1 < len(src) {
					i++
				}
				sb.WriteByte(src[i])
				i++
			}
			if i < len(src) {
				i++
			}
			out = append(out, vrmlTok{'s', sb.String()})
		case strings.IndexByte("{}[](),", c) >= 0:
			out = append(out, vrmlTok{'p', string(c)})
			i++
		default:
			j := i
			for j < len(src) && src[j] != ' ' && src[j] != '\t' && src[j] != '\n' && src[j] != '\r' && src[j] != '#' && src[j] != '"' && strings.IndexByte("{}[](),", src[j]) < 0 {
				j++
			}
			out = append(out, vrmlTok{'w', src[i:j]})
			i = j
		}
	}
	return append(out, vrmlTok{'e', ""})
}

type vrmlNode struct {
	typ    string
	fields map[string]any
}

var vrmlFieldArity = map[string]int{
	"translation": 3, "center": 3, "scale": 3, "rotation": 4, "scaleOrientation": 4,
	"size": 3, "radius": 1, "height": 1, "bottomRadius": 1, "creaseAngle": 1,
	"ambientIntensity": 1, "diffuseColor": 3, "emissiveColor": 3, "specularColor": 3,
	"shininess": 1, "transparency": 1, "xDimension": 1, "zDimension": 1,
	"xSpacing": 1, "zSpacing": 1, "fieldOfView": 1, "jump": 1, "visibilityLimit": 1,
	"speed": 1, "headlight": 1, "whichChoice": 1, "bboxCenter": 3, "bboxSize": 3,
	"colorPerVertex": 1, "normalPerVertex": 1, "solid": 1, "convex": 1,
	"beginCap": 1, "endCap": 1, "ccw": 1, "closed": 1, "startIndex": 1,
	"position": 3, "direction": 3, "intensity": 1, "on": 1, "attenuation": 3,
	"location": 3, "cutOffAngle": 1, "beamWidth": 1, "maxBack": 1, "maxFront": 1,
	"minBack": 1, "minFront": 1, "maxAngle": 1, "minAngle": 1, "diskAngle": 1,
	"focalDistance": 1, "skyColor": 3, "groundColor": 3, "color": 3,
}

type vrmlParser struct {
	toks []vrmlTok
	at   int
	defs map[string]*vrmlNode
}

func (p *vrmlParser) peek() vrmlTok { return p.toks[p.at] }

func (p *vrmlParser) next() vrmlTok {
	t := p.toks[p.at]
	if t.kind != 'e' {
		p.at++
	}
	return t
}

func (p *vrmlParser) acceptPunct(s string) bool {
	if t := p.peek(); t.kind == 'p' && t.text == s {
		p.next()
		return true
	}
	return false
}

func (p *vrmlParser) acceptWord(s string) bool {
	if t := p.peek(); t.kind == 'w' && t.text == s {
		p.next()
		return true
	}
	return false
}

func (p *vrmlParser) skipProto() {
	depth := 0
	for {
		t := p.peek()
		if t.kind == 'e' {
			return
		}
		p.next()
		if t.kind == 'p' {
			if t.text == "{" {
				depth++
			} else if t.text == "}" {
				depth--
				if depth <= 0 {
					return
				}
			}
		}
	}
}

func (p *vrmlParser) skipExternProto() {
	p.next() // name
	if p.peek().kind == 'p' && p.peek().text == "[" {
		p.skipBrackets("[", "]")
	}
	if p.peek().kind == 's' {
		p.next()
	} else if p.peek().kind == 'p' && p.peek().text == "[" {
		p.skipBrackets("[", "]")
	}
}

func (p *vrmlParser) skipBrackets(open, close string) {
	depth := 0
	for {
		t := p.peek()
		if t.kind == 'e' {
			return
		}
		p.next()
		if t.kind == 'p' {
			if t.text == open {
				depth++
			} else if t.text == close {
				depth--
				if depth <= 0 {
					return
				}
			}
		}
	}
}

func (p *vrmlParser) parseNode() *vrmlNode {
	if p.acceptWord("PROTO") {
		p.skipProto()
		return nil
	}
	if p.acceptWord("EXTERNPROTO") {
		p.skipExternProto()
		return nil
	}
	if p.acceptWord("DEF") {
		name := p.next().text
		n := p.parseNode()
		if n != nil && name != "" {
			p.defs[name] = n
		}
		return n
	}
	if p.acceptWord("USE") {
		return p.defs[p.next().text]
	}
	t := p.peek()
	if t.kind != 'w' {
		return nil
	}
	p.next()
	if !p.acceptPunct("{") {
		return nil
	}
	n := &vrmlNode{typ: t.text, fields: map[string]any{}}
	for {
		ft := p.peek()
		if ft.kind == 'e' {
			break
		}
		if ft.kind == 'p' && ft.text == "}" {
			p.next()
			break
		}
		if ft.kind == 'p' {
			p.next()
			continue
		}
		fname := p.next().text
		if fname == "IS" {
			p.next()
			continue
		}
		n.fields[fname] = p.parseValue(fname)
	}
	return n
}

func (p *vrmlParser) parseValue(field string) any {
	t := p.peek()
	if t.kind == 'p' && t.text == "[" {
		return p.parseList()
	}
	if t.kind == 'w' {
		switch t.text {
		case "DEF", "USE":
			return p.parseNode()
		case "TRUE":
			p.next()
			return true
		case "FALSE":
			p.next()
			return false
		case "NULL":
			p.next()
			return nil
		}
		if p.at+1 < len(p.toks) && p.toks[p.at+1].kind == 'p' && p.toks[p.at+1].text == "{" {
			return p.parseNode()
		}
		if _, err := strconv.ParseFloat(t.text, 64); err != nil {
			p.next()
			return t.text
		}
	}
	n := vrmlFieldArity[field]
	if n <= 0 {
		n = 1
	}
	var vals []float64
	for len(vals) < n {
		nt := p.peek()
		if nt.kind != 'w' {
			break
		}
		f, err := strconv.ParseFloat(nt.text, 64)
		if err != nil {
			break
		}
		p.next()
		vals = append(vals, f)
	}
	if n == 1 && len(vals) == 1 {
		return vals[0]
	}
	return vals
}

func (p *vrmlParser) parseList() any {
	p.next() // [
	var out []any
	for {
		t := p.peek()
		if t.kind == 'e' {
			break
		}
		if t.kind == 'p' && t.text == "]" {
			p.next()
			break
		}
		if t.kind == 'p' && (t.text == "," || t.text == ";") {
			p.next()
			continue
		}
		if t.kind == 'w' && (t.text == "DEF" || t.text == "USE") {
			out = append(out, p.parseNode())
			continue
		}
		if t.kind == 'w' && p.at+1 < len(p.toks) && p.toks[p.at+1].kind == 'p' && p.toks[p.at+1].text == "{" {
			out = append(out, p.parseNode())
			continue
		}
		if t.kind == 's' {
			p.next()
			out = append(out, t.text)
			continue
		}
		p.next()
		if f, err := strconv.ParseFloat(t.text, 64); err == nil {
			out = append(out, f)
		} else {
			out = append(out, t.text)
		}
	}
	return out
}

func vrmlFloats(v any) []float64 {
	switch x := v.(type) {
	case float64:
		return []float64{x}
	case []float64:
		return x
	case []any:
		var out []float64
		for _, it := range x {
			out = append(out, vrmlFloats(it)...)
		}
		return out
	}
	return nil
}

func vrmlFloat(v any, def float64) float64 {
	if f := vrmlFloats(v); len(f) > 0 {
		return f[0]
	}
	return def
}

func vrmlVec3(v any, dx, dy, dz float64) (float64, float64, float64) {
	f := vrmlFloats(v)
	if len(f) >= 3 {
		return f[0], f[1], f[2]
	}
	return dx, dy, dz
}

func vrmlNodes(v any) []*vrmlNode {
	switch x := v.(type) {
	case *vrmlNode:
		if x != nil {
			return []*vrmlNode{x}
		}
	case []any:
		var out []*vrmlNode
		for _, it := range x {
			if n, ok := it.(*vrmlNode); ok && n != nil {
				out = append(out, n)
			}
		}
		return out
	}
	return nil
}

type vrmlEval struct {
	m *ternMesh
}

func (e *vrmlEval) addMesh(verts [][3]float64, faces [][3]int, m ternMat4) {
	if len(verts) == 0 || len(faces) == 0 {
		return
	}
	if len(e.m.verts)+len(verts) > 20000 || len(e.m.faces)+len(faces) > 40000 {
		return
	}
	base := len(e.m.verts)
	for _, v := range verts {
		x, y, z := ternMatPoint(m, v[0], v[1], v[2])
		e.m.verts = append(e.m.verts, [3]float32{float32(x), float32(y), float32(z)})
	}
	for _, f := range faces {
		if f[0] >= 0 && f[1] >= 0 && f[2] >= 0 && f[0] < len(verts) && f[1] < len(verts) && f[2] < len(verts) {
			e.m.faces = append(e.m.faces, [3]int{base + f[0], base + f[1], base + f[2]})
		}
	}
}

func (e *vrmlEval) eval(n *vrmlNode, parent ternMat4, depth int) {
	if n == nil || depth > 64 || len(e.m.verts) > 20000 || len(e.m.faces) > 40000 {
		return
	}
	switch n.typ {
	case "Transform":
		tx, ty, tz := vrmlVec3(n.fields["translation"], 0, 0, 0)
		cx, cy, cz := vrmlVec3(n.fields["center"], 0, 0, 0)
		sx, sy, sz := vrmlVec3(n.fields["scale"], 1, 1, 1)
		rot := vrmlFloats(n.fields["rotation"])
		so := vrmlFloats(n.fields["scaleOrientation"])
		m := ternMatI()
		m = ternMatMul(m, ternMatTranslate(tx, ty, tz))
		m = ternMatMul(m, ternMatTranslate(cx, cy, cz))
		if len(rot) == 4 {
			m = ternMatMul(m, ternMatRotAxis(rot[0], rot[1], rot[2], rot[3]))
		}
		soM := ternMatI()
		if len(so) == 4 {
			soM = ternMatRotAxis(so[0], so[1], so[2], so[3])
		}
		m = ternMatMul(m, soM)
		m = ternMatMul(m, ternMatScale(sx, sy, sz))
		m = ternMatMul(m, ternMatTranspose(soM))
		m = ternMatMul(m, ternMatTranslate(-cx, -cy, -cz))
		e.evalChildren(n, ternMatMul(parent, m), depth+1)
	case "Group", "Anchor", "Collision", "Billboard":
		e.evalChildren(n, parent, depth+1)
	case "Switch":
		which := int(vrmlFloat(n.fields["whichChoice"], -1))
		kids := vrmlNodes(n.fields["children"])
		if which >= 0 && which < len(kids) {
			e.eval(kids[which], parent, depth+1)
		}
	case "LOD":
		kids := vrmlNodes(n.fields["level"])
		if len(kids) == 0 {
			kids = vrmlNodes(n.fields["children"])
		}
		if len(kids) > 0 {
			e.eval(kids[0], parent, depth+1)
		}
	case "Shape":
		if g, ok := n.fields["geometry"].(*vrmlNode); ok {
			e.evalGeometry(g, parent, depth+1)
		}
	}
}

func (e *vrmlEval) evalChildren(n *vrmlNode, m ternMat4, depth int) {
	for _, ch := range vrmlNodes(n.fields["children"]) {
		e.eval(ch, m, depth)
	}
}

func (e *vrmlEval) evalGeometry(g *vrmlNode, m ternMat4, depth int) {
	if g == nil || depth > 64 {
		return
	}
	switch g.typ {
	case "IndexedFaceSet":
		coord, _ := g.fields["coord"].(*vrmlNode)
		if coord == nil {
			return
		}
		pts := vrmlFloats(coord.fields["point"])
		nv := len(pts) / 3
		if nv == 0 || nv > 20000 {
			return
		}
		verts := make([][3]float64, nv)
		for i := 0; i < nv; i++ {
			verts[i] = [3]float64{pts[i*3], pts[i*3+1], pts[i*3+2]}
		}
		idx := vrmlFloats(g.fields["coordIndex"])
		var faces [][3]int
		var poly []int
		flush := func() {
			for k := 1; k+1 < len(poly); k++ {
				faces = append(faces, [3]int{poly[0], poly[k], poly[k+1]})
			}
			poly = poly[:0]
		}
		for _, v := range idx {
			n := int(v)
			if n < 0 {
				flush()
				continue
			}
			if n < nv {
				poly = append(poly, n)
			}
		}
		flush()
		e.addMesh(verts, faces, m)
	case "Box":
		sx, sy, sz := vrmlVec3(g.fields["size"], 2, 2, 2)
		hx, hy, hz := sx/2, sy/2, sz/2
		verts := [][3]float64{
			{-hx, -hy, -hz}, {hx, -hy, -hz}, {hx, hy, -hz}, {-hx, hy, -hz},
			{-hx, -hy, hz}, {hx, -hy, hz}, {hx, hy, hz}, {-hx, hy, hz},
		}
		faces := [][3]int{
			{4, 5, 6}, {4, 6, 7}, {1, 0, 3}, {1, 3, 2},
			{5, 1, 2}, {5, 2, 6}, {0, 4, 7}, {0, 7, 3},
			{3, 7, 6}, {3, 6, 2}, {0, 1, 5}, {0, 5, 4},
		}
		e.addMesh(verts, faces, m)
	case "Sphere":
		r := vrmlFloat(g.fields["radius"], 1)
		const lat, lon = 10, 16
		verts := make([][3]float64, 0, (lat+1)*(lon+1))
		for i := 0; i <= lat; i++ {
			theta := math.Pi * float64(i) / lat
			y := r * math.Cos(theta)
			rr := r * math.Sin(theta)
			for j := 0; j <= lon; j++ {
				phi := 2 * math.Pi * float64(j) / lon
				verts = append(verts, [3]float64{rr * math.Cos(phi), y, rr * math.Sin(phi)})
			}
		}
		var faces [][3]int
		for i := 0; i < lat; i++ {
			for j := 0; j < lon; j++ {
				a := i*(lon+1) + j
				b := a + 1
				c := a + lon + 2
				d := a + lon + 1
				faces = append(faces, [3]int{a, b, c}, [3]int{a, c, d})
			}
		}
		e.addMesh(verts, faces, m)
	case "Cylinder":
		r := vrmlFloat(g.fields["radius"], 1)
		h := vrmlFloat(g.fields["height"], 2)
		const seg = 16
		var verts [][3]float64
		for j := 0; j < seg; j++ {
			phi := 2 * math.Pi * float64(j) / seg
			x, z := r*math.Cos(phi), r*math.Sin(phi)
			verts = append(verts, [3]float64{x, -h / 2, z}, [3]float64{x, h / 2, z})
		}
		topC := len(verts)
		verts = append(verts, [3]float64{0, h / 2, 0})
		botC := len(verts)
		verts = append(verts, [3]float64{0, -h / 2, 0})
		var faces [][3]int
		for j := 0; j < seg; j++ {
			bj, tj := 2*j, 2*j+1
			nj := (j + 1) % seg
			bj1, tj1 := 2*nj, 2*nj+1
			faces = append(faces, [3]int{bj, tj, tj1}, [3]int{bj, tj1, bj1})
			if g.fields["endCap"] != false {
				faces = append(faces, [3]int{topC, tj1, tj})
			}
			if g.fields["beginCap"] != false {
				faces = append(faces, [3]int{botC, bj, bj1})
			}
		}
		e.addMesh(verts, faces, m)
	case "Cone":
		r := vrmlFloat(g.fields["bottomRadius"], 1)
		h := vrmlFloat(g.fields["height"], 2)
		const seg = 16
		var verts [][3]float64
		for j := 0; j < seg; j++ {
			phi := 2 * math.Pi * float64(j) / seg
			verts = append(verts, [3]float64{r * math.Cos(phi), -h / 2, r * math.Sin(phi)})
		}
		apex := len(verts)
		verts = append(verts, [3]float64{0, h / 2, 0})
		botC := len(verts)
		verts = append(verts, [3]float64{0, -h / 2, 0})
		var faces [][3]int
		for j := 0; j < seg; j++ {
			bj := j
			bj1 := (j + 1) % seg
			faces = append(faces, [3]int{bj, apex, bj1})
			if g.fields["beginCap"] != false {
				faces = append(faces, [3]int{botC, bj, bj1})
			}
		}
		e.addMesh(verts, faces, m)
	case "ElevationGrid":
		xd := int(vrmlFloat(g.fields["xDimension"], 0))
		zd := int(vrmlFloat(g.fields["zDimension"], 0))
		dx := vrmlFloat(g.fields["xSpacing"], 1)
		dz := vrmlFloat(g.fields["zSpacing"], 1)
		hs := vrmlFloats(g.fields["height"])
		if xd < 2 || zd < 2 || xd > 256 || zd > 256 || len(hs) < xd*zd {
			return
		}
		verts := make([][3]float64, xd*zd)
		for i := 0; i < zd; i++ {
			for j := 0; j < xd; j++ {
				verts[i*xd+j] = [3]float64{float64(j) * dx, hs[i*xd+j], float64(i) * dz}
			}
		}
		var faces [][3]int
		for i := 0; i+1 < zd; i++ {
			for j := 0; j+1 < xd; j++ {
				a := i*xd + j
				b := a + 1
				d := a + xd
				c := d + 1
				faces = append(faces, [3]int{a, d, c}, [3]int{a, c, b})
			}
		}
		e.addMesh(verts, faces, m)
	}
}

func ternParseVRML(src string) (*ternMesh, bool) {
	trim := strings.TrimSpace(strings.TrimPrefix(src, "\ufeff"))
	if strings.HasPrefix(trim, "#VRML V1") {
		return nil, false
	}
	if !strings.HasPrefix(trim, "#VRML") && !strings.HasPrefix(trim, "#X3D") {
		return nil, false
	}
	p := &vrmlParser{toks: vrmlLex(src), defs: map[string]*vrmlNode{}}
	e := &vrmlEval{m: &ternMesh{}}
	for p.peek().kind != 'e' {
		t := p.peek()
		if t.kind == 'w' {
			switch t.text {
			case "PROFILE", "COMPONENT":
				p.next()
				p.next()
				continue
			case "UNIT":
				p.next()
				p.next()
				p.next()
				p.next()
				continue
			case "META":
				p.next()
				p.next()
				p.next()
				continue
			case "IMPORT":
				p.next()
				p.next()
				p.acceptWord("AS")
				p.next()
				continue
			case "EXPORT":
				p.next()
				p.acceptWord("AS")
				p.next()
				continue
			case "ROUTE":
				p.next()
				p.next()
				p.acceptWord("TO")
				p.next()
				continue
			case "PROTO", "EXTERNPROTO":
				p.parseNode()
				continue
			}
		}
		if p.acceptPunct(";") || p.acceptPunct(",") {
			continue
		}
		n := p.parseNode()
		if n != nil {
			e.eval(n, ternMatI(), 0)
		}
	}
	return e.m, len(e.m.verts) > 0 && len(e.m.faces) > 0
}

// ---- USD ASCII (.usda / .usd text) ----

type usdTok struct {
	kind byte // 'w' word, 's' string, 'p' punct, 'e' eof
	text string
}

func usdLex(src string) []usdTok {
	var out []usdTok
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"':
			i++
			var sb strings.Builder
			for i < len(src) && src[i] != '"' {
				if src[i] == '\\' && i+1 < len(src) {
					i++
				}
				sb.WriteByte(src[i])
				i++
			}
			if i < len(src) {
				i++
			}
			out = append(out, usdTok{'s', sb.String()})
		case c == '@':
			i++
			j := i
			for i < len(src) && src[i] != '@' {
				i++
			}
			out = append(out, usdTok{'s', src[j:i]})
			if i < len(src) {
				i++
			}
		case strings.IndexByte("{}[]()=,;", c) >= 0:
			out = append(out, usdTok{'p', string(c)})
			i++
		default:
			j := i
			for j < len(src) && src[j] != ' ' && src[j] != '\t' && src[j] != '\n' && src[j] != '\r' && src[j] != '#' && src[j] != '"' && src[j] != '@' && strings.IndexByte("{}[]()=,;", src[j]) < 0 {
				j++
			}
			out = append(out, usdTok{'w', src[i:j]})
			i = j
		}
	}
	return append(out, usdTok{'e', ""})
}

type usdPrim struct {
	typ      string
	attrs    map[string]any
	order    []string
	children []*usdPrim
}

type usdParser struct {
	toks   []usdTok
	at     int
	upAxis string
}

func (p *usdParser) peek() usdTok { return p.toks[p.at] }

func (p *usdParser) next() usdTok {
	t := p.toks[p.at]
	if t.kind != 'e' {
		p.at++
	}
	return t
}

func (p *usdParser) acceptPunct(s string) bool {
	if t := p.peek(); t.kind == 'p' && t.text == s {
		p.next()
		return true
	}
	return false
}

func (p *usdParser) skipBalanced(open, close string) {
	depth := 0
	for {
		t := p.peek()
		if t.kind == 'e' {
			return
		}
		p.next()
		if t.kind == 'p' {
			if t.text == open {
				depth++
			} else if t.text == close {
				depth--
				if depth <= 0 {
					return
				}
			}
		}
	}
}

func (p *usdParser) parseLayerMeta() {
	p.next() // (
	for {
		t := p.peek()
		if t.kind == 'e' {
			return
		}
		if t.kind == 'p' && t.text == ")" {
			p.next()
			return
		}
		if t.kind == 'w' && p.at+1 < len(p.toks) && p.toks[p.at+1].kind == 'p' && p.toks[p.at+1].text == "=" {
			name := p.next().text
			p.next()
			val := p.value()
			if name == "upAxis" {
				if s, ok := val.(string); ok {
					p.upAxis = s
				}
			}
			continue
		}
		p.next()
	}
}

func (p *usdParser) value() any {
	t := p.peek()
	if t.kind == 'p' {
		switch t.text {
		case "[":
			p.next()
			var out []any
			for {
				nt := p.peek()
				if nt.kind == 'e' {
					break
				}
				if nt.kind == 'p' && nt.text == "]" {
					p.next()
					break
				}
				if nt.kind == 'p' && (nt.text == "," || nt.text == ";") {
					p.next()
					continue
				}
				out = append(out, p.value())
			}
			return out
		case "(":
			p.next()
			var out []any
			for {
				nt := p.peek()
				if nt.kind == 'e' {
					break
				}
				if nt.kind == 'p' && nt.text == ")" {
					p.next()
					break
				}
				if nt.kind == 'p' && (nt.text == "," || nt.text == ";") {
					p.next()
					continue
				}
				out = append(out, p.value())
			}
			return out
		case "{":
			p.skipBalanced("{", "}")
			return nil
		}
	}
	if t.kind == 'e' {
		return nil
	}
	p.next()
	if t.kind == 's' {
		return t.text
	}
	if f, err := strconv.ParseFloat(t.text, 64); err == nil {
		return f
	}
	return t.text
}

func (p *usdParser) parsePrim() *usdPrim {
	p.next() // def / over / class
	typ := ""
	if p.peek().kind == 'w' {
		typ = p.next().text
	}
	if p.peek().kind == 's' {
		p.next()
	}
	for p.peek().kind == 'p' && p.peek().text == "(" {
		p.skipBalanced("(", ")")
	}
	if !p.acceptPunct("{") {
		return nil
	}
	pr := &usdPrim{typ: typ, attrs: map[string]any{}}
	for {
		t := p.peek()
		if t.kind == 'e' {
			break
		}
		if t.kind == 'p' && t.text == "}" {
			p.next()
			break
		}
		if t.kind == 'w' && (t.text == "def" || t.text == "over" || t.text == "class") {
			if ch := p.parsePrim(); ch != nil {
				pr.children = append(pr.children, ch)
			}
			continue
		}
		if t.kind == 'p' && (t.text == ";" || t.text == ",") {
			p.next()
			continue
		}
		if t.kind == 'p' && t.text == "(" {
			p.skipBalanced("(", ")")
			continue
		}
		var pre []usdTok
		for {
			t2 := p.peek()
			if t2.kind == 'e' || (t2.kind == 'p' && (t2.text == "=" || t2.text == "{" || t2.text == "}")) {
				break
			}
			pre = append(pre, p.next())
		}
		if p.peek().kind == 'p' && p.peek().text == "{" {
			p.skipBalanced("{", "}")
			continue
		}
		if !p.acceptPunct("=") {
			continue
		}
		val := p.value()
		if len(pre) > 0 {
			name := pre[len(pre)-1].text
			pr.attrs[name] = val
			pr.order = append(pr.order, name)
		}
	}
	return pr
}

func (p *usdParser) parseDoc() *usdPrim {
	root := &usdPrim{typ: "Root", attrs: map[string]any{}}
	for p.peek().kind != 'e' {
		t := p.peek()
		if t.kind == 'p' && t.text == "(" {
			p.parseLayerMeta()
			continue
		}
		if t.kind == 'w' && (t.text == "def" || t.text == "over" || t.text == "class") {
			if pr := p.parsePrim(); pr != nil {
				root.children = append(root.children, pr)
			}
			continue
		}
		p.next()
	}
	return root
}

func usdFloats(v any) []float64 {
	switch x := v.(type) {
	case float64:
		return []float64{x}
	case []any:
		var out []float64
		for _, it := range x {
			out = append(out, usdFloats(it)...)
		}
		return out
	}
	return nil
}

func usdStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, it := range x {
			out = append(out, usdStrings(it)...)
		}
		return out
	}
	return nil
}

func usdOpMatrix(name string, v any) (ternMat4, bool) {
	switch {
	case strings.HasSuffix(name, ":translate"):
		f := usdFloats(v)
		if len(f) < 3 {
			return ternMatI(), false
		}
		return ternMatTranslate(f[0], f[1], f[2]), true
	case strings.HasSuffix(name, ":scale"):
		f := usdFloats(v)
		if len(f) < 3 {
			return ternMatI(), false
		}
		return ternMatScale(f[0], f[1], f[2]), true
	case strings.HasSuffix(name, ":rotateX"):
		f := usdFloats(v)
		if len(f) < 1 {
			return ternMatI(), false
		}
		return ternMatRotX(f[0] * math.Pi / 180), true
	case strings.HasSuffix(name, ":rotateY"):
		f := usdFloats(v)
		if len(f) < 1 {
			return ternMatI(), false
		}
		return ternMatRotY(f[0] * math.Pi / 180), true
	case strings.HasSuffix(name, ":rotateZ"):
		f := usdFloats(v)
		if len(f) < 1 {
			return ternMatI(), false
		}
		return ternMatRotZ(f[0] * math.Pi / 180), true
	case strings.HasSuffix(name, ":rotateXYZ"):
		f := usdFloats(v)
		if len(f) < 3 {
			return ternMatI(), false
		}
		return ternMatMul(ternMatRotZ(f[2]*math.Pi/180), ternMatMul(ternMatRotY(f[1]*math.Pi/180), ternMatRotX(f[0]*math.Pi/180))), true
	case strings.HasSuffix(name, ":rotateZYX"):
		f := usdFloats(v)
		if len(f) < 3 {
			return ternMatI(), false
		}
		return ternMatMul(ternMatRotX(f[0]*math.Pi/180), ternMatMul(ternMatRotY(f[1]*math.Pi/180), ternMatRotZ(f[2]*math.Pi/180))), true
	case strings.HasSuffix(name, ":orient"):
		f := usdFloats(v)
		if len(f) < 4 {
			return ternMatI(), false
		}
		return ternMatRotQuat(f[1], f[2], f[3], f[0]), true // USD quatf is (w, x, y, z)
	case strings.HasSuffix(name, ":transform"):
		f := usdFloats(v)
		if len(f) < 16 {
			return ternMatI(), false
		}
		// USD stores row-vector matrices (translation in row 3): transpose
		// into our column-vector layout.
		var m ternMat4
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				m[r*4+c] = f[c*4+r]
			}
		}
		return m, true
	}
	return ternMatI(), false
}

func usdXform(pr *usdPrim) ternMat4 {
	names := usdStrings(pr.attrs["xformOpOrder"])
	if len(names) == 0 {
		for _, n := range pr.order {
			if strings.HasPrefix(n, "xformOp:") {
				names = append(names, n)
			}
		}
	}
	m := ternMatI()
	for _, raw := range names {
		name := raw
		invert := false
		if strings.HasPrefix(name, "!invert!") {
			invert = true
			name = strings.TrimPrefix(name, "!invert!")
		}
		if name == "resetXformStack" {
			continue
		}
		op, ok := usdOpMatrix(name, pr.attrs[name])
		if !ok {
			continue
		}
		if invert {
			op = ternMatInvAffine(op)
		}
		m = ternMatMul(m, op)
	}
	return m
}

func usdAddMesh(pr *usdPrim, m *ternMesh, world ternMat4) {
	pts := usdFloats(pr.attrs["points"])
	counts := usdFloats(pr.attrs["faceVertexCounts"])
	indices := usdFloats(pr.attrs["faceVertexIndices"])
	if len(pts) < 9 || len(pts)%3 != 0 || len(counts) == 0 || len(indices) == 0 {
		return
	}
	nv := len(pts) / 3
	if nv > 20000 || len(m.verts)+nv > 20000 {
		return
	}
	base := len(m.verts)
	for i := 0; i < nv; i++ {
		x, y, z := ternMatPoint(world, pts[i*3], pts[i*3+1], pts[i*3+2])
		m.verts = append(m.verts, [3]float32{float32(x), float32(y), float32(z)})
	}
	at := 0
	for _, cf := range counts {
		n := int(math.Round(cf))
		if n < 3 || at+n > len(indices) {
			break
		}
		ids := indices[at : at+n]
		at += n
		for k := 1; k+1 < n; k++ {
			a, b, c := int(math.Round(ids[0])), int(math.Round(ids[k])), int(math.Round(ids[k+1]))
			if a < 0 || b < 0 || c < 0 || a >= nv || b >= nv || c >= nv {
				continue
			}
			if len(m.faces) >= 40000 {
				return
			}
			m.faces = append(m.faces, [3]int{base + a, base + b, base + c})
		}
	}
}

func ternParseUSD(src string) (*ternMesh, bool) {
	trim := strings.TrimSpace(strings.TrimPrefix(src, "\ufeff"))
	if !strings.HasPrefix(trim, "#usda") {
		return nil, false
	}
	p := &usdParser{toks: usdLex(src)}
	root := p.parseDoc()
	m := &ternMesh{}
	var walk func(pr *usdPrim, parent ternMat4, depth int)
	walk = func(pr *usdPrim, parent ternMat4, depth int) {
		if pr == nil || depth > 64 || len(m.verts) > 20000 || len(m.faces) > 40000 {
			return
		}
		world := ternMatMul(parent, usdXform(pr))
		if pr.typ == "Mesh" {
			usdAddMesh(pr, m, world)
		}
		for _, ch := range pr.children {
			walk(ch, world, depth+1)
		}
	}
	walk(root, ternMatI(), 0)
	if len(m.verts) == 0 || len(m.faces) == 0 {
		return nil, false
	}
	if strings.EqualFold(p.upAxis, "Z") {
		zUp := ternMatRotX(-math.Pi / 2)
		for i := range m.verts {
			v := m.verts[i]
			x, y, z := ternMatPoint(zUp, float64(v[0]), float64(v[1]), float64(v[2]))
			m.verts[i] = [3]float32{float32(x), float32(y), float32(z)}
		}
	}
	return m, true
}
