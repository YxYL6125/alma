package app

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// ternGLTFBuffer builds the binary buffer for a unit triangle: three float32
// positions followed by three uint16 indices.
func ternGLTFBuffer() []byte {
	b := make([]byte, 42)
	for i, v := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	for i, v := range []uint16{0, 1, 2} {
		binary.LittleEndian.PutUint16(b[36+i*2:], v)
	}
	return b
}

func ternGLTFJSON(uri string) string {
	return fmt.Sprintf(`{
		"asset":{"version":"2.0"},
		"scene":0,
		"scenes":[{"nodes":[0]}],
		"nodes":[{"mesh":0,"translation":[2,0,0],"children":[1]},{"mesh":0,"translation":[0,3,0],"scale":[0.5,0.5,0.5]}],
		"meshes":[{"primitives":[{"attributes":{"POSITION":0},"indices":1}]}],
		"accessors":[
			{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"},
			{"bufferView":1,"componentType":5123,"count":3,"type":"SCALAR"}
		],
		"bufferViews":[
			{"buffer":0,"byteOffset":0,"byteLength":36},
			{"buffer":0,"byteOffset":36,"byteLength":6}
		],
		"buffers":[{"byteLength":42,"uri":%q}]
	}`, uri)
}

func ternGLB(js string) string {
	pad := (4 - len(js)%4) % 4
	jsPadded := js + strings.Repeat(" ", pad)
	bin := ternGLTFBuffer()
	binPad := (4 - len(bin)%4) % 4
	binPadded := append(append([]byte{}, bin...), make([]byte, binPad)...)
	total := 12 + 8 + len(jsPadded) + 8 + len(binPadded)
	var out []byte
	hdr := make([]byte, 12)
	copy(hdr, "glTF")
	binary.LittleEndian.PutUint32(hdr[4:], 2)
	binary.LittleEndian.PutUint32(hdr[8:], uint32(total))
	out = append(out, hdr...)
	chunk := make([]byte, 8)
	binary.LittleEndian.PutUint32(chunk, uint32(len(jsPadded)))
	binary.LittleEndian.PutUint32(chunk[4:], 0x4E4F534A)
	out = append(out, chunk...)
	out = append(out, jsPadded...)
	binary.LittleEndian.PutUint32(chunk, uint32(len(binPadded)))
	binary.LittleEndian.PutUint32(chunk[4:], 0x004E4942)
	out = append(out, chunk...)
	out = append(out, binPadded...)
	return string(out)
}

func TestTernMd3DGLTF(t *testing.T) {
	buf := ternGLTFBuffer()
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)
	m, ok := ternParseMesh("gltf", ternGLTFJSON(uri))
	if !ok || len(m.verts) != 6 || len(m.faces) != 2 {
		t.Fatalf("gltf mesh = %+v, %v", m, ok)
	}
	// The first node is translated +2 in x and carries a second, scaled and
	// y-translated instance as a child: the two triangles must sit 3 apart
	// in y after centering.
	var minY, maxY float32 = m.verts[0][1], m.verts[0][1]
	for _, v := range m.verts {
		minY, maxY = min(minY, v[1]), max(maxY, v[1])
	}
	if maxY-minY < 2 {
		t.Fatalf("node transforms not applied: y range [%g, %g]", minY, maxY)
	}

	glb, ok := ternParseMesh("glb", ternGLB(strings.Replace(ternGLTFJSON(""), `,"uri":""`, "", 1)))
	if !ok || len(glb.verts) != 6 || len(glb.faces) != 2 {
		t.Fatalf("glb mesh = %+v, %v", glb, ok)
	}
	// A .gltf with an external buffer fails closed.
	if _, ok := ternParseMesh("gltf", ternGLTFJSON("model.bin")); ok {
		t.Fatal("gltf with external buffer should fail")
	}
}

func TestTernMd3DVRML(t *testing.T) {
	scene := `#VRML V2.0 utf8
Transform {
  translation 1 2 3
  children [
    Shape {
      geometry IndexedFaceSet {
        coord Coordinate { point [ 0 0 0, 1 0 0, 0 1 0 ] }
        coordIndex [ 0 1 2 -1 ]
      }
    }
    DEF BoxShape Shape { geometry Box { size 2 4 6 } }
  ]
}
`
	m, ok := ternParseMesh("wrl", scene)
	if !ok || len(m.verts) != 11 || len(m.faces) != 13 {
		t.Fatalf("vrml mesh = %+v, %v", m, ok)
	}
	x5 := `#X3D V3.3 utf8
PROFILE Interchange
Shape {
  geometry Sphere { radius 1 }
}
`
	xs, ok := ternParseMesh("x3dv", x5)
	if !ok || len(xs.faces) == 0 {
		t.Fatalf("x3d mesh = %+v, %v", xs, ok)
	}
	if _, ok := ternParseMesh("vrml", "#VRML V1.0 ascii\nShape { geometry Box {} }\n"); ok {
		t.Fatal("VRML 1.0 should fail")
	}
}

func TestTernMd3DUSD(t *testing.T) {
	src := `#usda 1.0
(
    upAxis = "Z"
    metersPerUnit = 1
)

def Xform "Root"
{
    float3 xformOp:translate = (0, 0, 10)
    uniform token[] xformOpOrder = ["xformOp:translate"]

    def Mesh "Tri"
    {
        int[] faceVertexCounts = [3]
        int[] faceVertexIndices = [0, 1, 2]
        point3f[] points = [(0, 0, 0), (1, 0, 0), (0, 1, 0)]
    }
}
`
	m, ok := ternParseMesh("usda", src)
	if !ok || len(m.verts) != 3 || len(m.faces) != 1 {
		t.Fatalf("usda mesh = %+v, %v", m, ok)
	}
	// The translate (0,0,10) applies first, then Z-up turns Y-up (x,z,-y);
	// after centering vertex 0 sits at (-0.5, 0, 0.5).
	v0 := m.verts[0]
	if math.Abs(float64(v0[0]+0.5)) > 1e-4 || math.Abs(float64(v0[1])) > 1e-4 || math.Abs(float64(v0[2]-0.5)) > 1e-4 {
		t.Fatalf("usda transform/upAxis not applied: vertex 0 = %v", v0)
	}
	if _, ok := ternParseMesh("usd", "PXR-USDC\x00\x01binary"); ok {
		t.Fatal("usdc binary should fall back")
	}
}

func TestTernMd3DNewFormatsRender(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	var ms *msgUIState
	_ = ui.NewTester(func(c *ui.Context) {
		ms = a.msgMarkdown(a.palette(c))
		ui.Text(c, "ok")
	}, 400, 100)
	buf := ternGLTFBuffer()
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)
	fixtures := map[string]string{
		"gltf": ternGLTFJSON(uri),
		"wrl":  "#VRML V2.0 utf8\nShape { geometry Box { size 1 1 1 } }\n",
		"usda": "#usda 1.0\ndef Mesh \"M\"\n{\n int[] faceVertexCounts = [3]\n int[] faceVertexIndices = [0, 1, 2]\n point3f[] points = [(0,0,0), (1,0,0), (0,1,0)]\n}\n",
	}
	for lang, src := range fixtures {
		tt := ternTestView(t, "```"+lang+"\n"+src+"\n```\n", &ms.prose, 700, 500)
		if !tt.HasText(strings.ToUpper(lang)+" model") || !tt.HasText("Reset View") {
			t.Fatalf("%s header missing: %q", lang, tt.Texts())
		}
		if err := tt.Click("Source"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText(strings.SplitN(strings.TrimSpace(src), "\n", 2)[0]) {
			t.Fatalf("%s source missing: %q", lang, tt.Texts())
		}
	}
}
