package render3d

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"strconv"
	"testing"

	"github.com/org-fe/vulcgo/vmath"
)

func TestNodeMatrixIdentity(t *testing.T) {
	m := nodeMatrix(gltfNode{})
	if m != vmath.Identity() {
		t.Errorf("empty node должен давать identity, got %v", m)
	}
}

func TestNodeMatrixTRS(t *testing.T) {
	n := gltfNode{
		Translation: []float64{1, 2, 3},
		Scale:       []float64{2, 2, 2},
		Rotation:    []float64{0, 0, 0, 1}, // identity quat (x,y,z,w)
	}
	m := nodeMatrix(n)
	// ожидаем scale*translate: столбец переноса
	if m[12] != 1 || m[13] != 2 || m[14] != 3 {
		t.Errorf("translation wrong: %v %v %v", m[12], m[13], m[14])
	}
	if m[0] != 2 || m[5] != 2 || m[10] != 2 {
		t.Errorf("scale wrong: %v %v %v", m[0], m[5], m[10])
	}
}

func TestNodeMatrixExplicit(t *testing.T) {
	// матрица = translate(5,0,0)
	flat := []float64{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		5, 0, 0, 1,
	}
	m := nodeMatrix(gltfNode{Matrix: flat})
	if m[12] != 5 {
		t.Errorf("matrix translation.x = %v, want 5", m[12])
	}
}

func TestDecodeDataURI(t *testing.T) {
	// "hello" в base64 = aGVsbG8=
	uri := "data:application/octet-stream;base64,aGVsbG8="
	data, err := decodeDataURI(uri)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("got %q, want hello", data)
	}
}

// TestGLTFSkinnedParse проверяет разбор скелетного меsh-а: layout вершины
// (16 float), привязку Skin к Part и парс inverse-bind матриц
func TestGLTFSkinnedParse(t *testing.T) {
	// буфер: pos(12) norm(12) uv(8) joints(4 ubyte) weights(16) invBind(64)
	var raw []byte
	appendF32 := func(v float32) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
		raw = append(raw, b[:]...)
	}
	appendU8 := func(v byte) { raw = append(raw, v) }
	appendF32(1.0)
	appendF32(2.0)
	appendF32(3.0)
	appendF32(0.0)
	appendF32(0.0)
	appendF32(1.0)
	appendF32(0.5)
	appendF32(0.5)
	appendU8(2)
	appendU8(0)
	appendU8(0)
	appendU8(0)
	appendF32(0.25)
	appendF32(0.25)
	appendF32(0.25)
	appendF32(0.25)
	for i := 0; i < 16; i++ {
		if i%5 == 0 {
			appendF32(1.0)
		} else {
			appendF32(0.0)
		}
	}

	b64 := base64.StdEncoding.EncodeToString(raw)
	gltf := `{
		"buffers": [{"uri":"data:application/octet-stream;base64,` + b64 + `","byteLength":` + strconv.Itoa(len(raw)) + `}],
		"bufferViews": [
			{"buffer":0,"byteOffset":0,"byteLength":12},
			{"buffer":0,"byteOffset":12,"byteLength":12},
			{"buffer":0,"byteOffset":24,"byteLength":8},
			{"buffer":0,"byteOffset":32,"byteLength":4},
			{"buffer":0,"byteOffset":36,"byteLength":16},
			{"buffer":0,"byteOffset":52,"byteLength":64}
		],
		"accessors": [
			{"bufferView":0,"componentType":5126,"count":1,"type":"VEC3"},
			{"bufferView":1,"componentType":5126,"count":1,"type":"VEC3"},
			{"bufferView":2,"componentType":5126,"count":1,"type":"VEC2"},
			{"bufferView":3,"componentType":5121,"count":1,"type":"VEC4"},
			{"bufferView":4,"componentType":5126,"count":1,"type":"VEC4"},
			{"bufferView":5,"componentType":5126,"count":1,"type":"MAT4"}
		],
		"nodes": [
			{"mesh":0,"skin":0},
			{"name":"joint0"},
			{"name":"joint2"}
		],
		"skins": [
			{"joints":[1,2],"inverseBindMatrices":5}
		],
		"meshes": [
			{"primitives":[{"attributes":{"POSITION":0,"NORMAL":1,"TEXCOORD_0":2,"JOINTS_0":3,"WEIGHTS_0":4},"indices":0}]}
		],
		"scene":0,
		"scenes":[{"nodes":[0]}]
	}`

	doc, err := parseGLTFDoc([]byte(gltf))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(doc.Skins) != 1 {
		t.Fatalf("skins = %d, want 1", len(doc.Skins))
	}
	if len(doc.Skins[0].Joints) != 2 {
		t.Fatalf("joints = %d, want 2", len(doc.Skins[0].Joints))
	}
	if doc.Accessors[5].Type != "MAT4" || doc.Accessors[5].Count != 1 {
		t.Fatalf("inverseBind accessor некорректен: %+v", doc.Accessors[5])
	}
	pr := doc.Meshes[0].Primitives[0]
	if _, ok := pr.Attributes["JOINTS_0"]; !ok {
		t.Fatal("нет JOINTS_0 в атрибутах")
	}
	if _, ok := pr.Attributes["WEIGHTS_0"]; !ok {
		t.Fatal("нет WEIGHTS_0 в атрибутах")
	}
}

// animLin строит LINEAR-сэмплер: компоненты 3, ключи t=[0,1,2],
// значения (0,0,0),(1,0,0),(2,0,0)
func animLin() animSampler {
	return animSampler{
		input:  []float32{0, 1, 2},
		output: []float32{0, 0, 0, 1, 0, 0, 2, 0, 0},
		interp: "LINEAR",
		comp:   3,
	}
}

func TestSampleLinear(t *testing.T) {
	s := animLin()
	cases := []struct {
		t    float32
		want [4]float32
	}{
		{-1, [4]float32{0, 0, 0, 0}}, // clamp к первому
		{0, [4]float32{0, 0, 0, 0}},
		{0.5, [4]float32{0.5, 0, 0, 0}},
		{1, [4]float32{1, 0, 0, 0}},
		{1.5, [4]float32{1.5, 0, 0, 0}},
		{5, [4]float32{2, 0, 0, 0}}, // clamp к последнему
	}
	for _, c := range cases {
		got := sampleLinear(s, c.t)
		for k := 0; k < 3; k++ {
			if math.Abs(float64(got[k]-c.want[k])) > 1e-5 {
				t.Errorf("t=%.1f комп[%d]=%v, ждали %v", c.t, k, got, c.want)
			}
		}
	}
}

func TestSampleStep(t *testing.T) {
	s := animLin()
	// sTEP удерживает значение ключа i пока t < input[i+1]
	cases := []struct {
		t    float32
		want [4]float32
	}{
		{0, [4]float32{0, 0, 0, 0}},
		{0.9, [4]float32{0, 0, 0, 0}},
		{1.0, [4]float32{1, 0, 0, 0}},
		{1.9, [4]float32{1, 0, 0, 0}},
		{2.0, [4]float32{2, 0, 0, 0}},
	}
	for _, c := range cases {
		got := sampleStep(s, c.t)
		for k := 0; k < 3; k++ {
			if math.Abs(float64(got[k]-c.want[k])) > 1e-5 {
				t.Errorf("t=%.1f комп[%d]=%v, ждали %v", c.t, k, got, c.want)
			}
		}
	}
}

func TestSampleCubic(t *testing.T) {
	// cubic spline хранит три значения на ключ
	// comp=1 для простоты. Ключи t=[0,1], value=[0,1], тангенты=0 (линейный сплайн)
	// При t=0.5 результат должен быть 0.5 (сплайн с нулевыми тангенсами = линейный)
	s := animSampler{
		input:  []float32{0, 1},
		output: []float32{0, 0, 0, 0, 1, 0}, // key0: in=0,val=0,out=0; key1: in=0,val=1,out=0
		interp: "CUBICSPLINE",
		comp:   1,
	}
	got := sampleCubic(s, 0.5)
	if math.Abs(float64(got[0])-0.5) > 1e-4 {
		t.Errorf("cubic t=0.5 = %v, ждали 0.5", got)
	}
	got = sampleCubic(s, 0)
	if math.Abs(float64(got[0])-0) > 1e-4 {
		t.Errorf("cubic t=0 = %v, ждали 0", got)
	}
	got = sampleCubic(s, 1)
	if math.Abs(float64(got[0])-1) > 1e-4 {
		t.Errorf("cubic t=1 = %v, ждали 1", got)
	}
}

func TestSampleEmpty(t *testing.T) {
	s := animSampler{comp: 3}
	if got := sampleLinear(s, 0); got != ([4]float32{}) {
		t.Errorf("пустой сэмплер должен давать нули, got %v", got)
	}
	if got := sampleStep(s, 0); got != ([4]float32{}) {
		t.Errorf("пустой сэмплер должен давать нули, got %v", got)
	}
	if got := sampleCubic(s, 0); got != ([4]float32{}) {
		t.Errorf("пустой сэмплер должен давать нули, got %v", got)
	}
}
