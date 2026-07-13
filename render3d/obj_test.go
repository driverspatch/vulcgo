// SPDX-License-Identifier: MIT
//
// obj_test - чистый парсинг OBJ без GPU (parseOBJ/packIndices/parseFaceIndex)

package render3d

import (
	"strings"
	"testing"
)

func TestParseOBJBasic(t *testing.T) {
	src := `
v -1 -1 0
v 1 -1 0
v 1 1 0
v -1 1 0
vt 0 0
vt 1 0
vt 1 1
vt 0 1
vn 0 0 1
f 1/1/1 2/2/1 3/3/1 4/4/1
`
	verts, idx, err := parseOBJ(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	// квад -> 2 треугольника -> 6 индексов
	if len(idx) != 6 {
		t.Fatalf("индексов %d, ждали 6", len(idx))
	}
	if len(verts) != 6*vertFloats {
		t.Fatalf("вершин %d float, ждали %d", len(verts), 6*vertFloats)
	}
	// первый треугольник: вершины 0,1,2
	if idx[0] != 0 || idx[1] != 1 || idx[2] != 2 {
		t.Fatalf("первый tri idx = %v, ждали 0,1,2", idx[:3])
	}
	// позиция первой вершины (-1,-1,0)
	if verts[0] != -1 || verts[1] != -1 || verts[2] != 0 {
		t.Fatalf("pos0 = %v, ждали -1,-1,0", verts[:3])
	}
}

func TestParseOBJNoNormalsUV(t *testing.T) {
	src := `
v 0 0 0
v 1 0 0
v 0 1 0
f 1 2 3
`
	verts, _, err := parseOBJ(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	// без vt/vn нормали и uv нули, но парсинг проходит
	if len(verts) != 3*vertFloats {
		t.Fatalf("вершин %d, ждали %d", len(verts), 3*vertFloats)
	}
}

func TestParseOBJEmpty(t *testing.T) {
	_, _, err := parseOBJ(strings.NewReader("v 0 0 0\n"))
	if err == nil {
		t.Fatal("ждали ошибку: 0 граней")
	}
}

func TestParseOBJNegativeIndex(t *testing.T) {
	// отрицательные индексы (отсчёт с конца)
	src := "v 0 0 0\nv 1 0 0\nv 0 1 0\nf -3 -2 -1\n"
	_, idx, err := parseOBJ(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if idx[0] != 0 || idx[1] != 1 || idx[2] != 2 {
		t.Fatalf("idx = %v, ждали 0,1,2", idx)
	}
}

func TestPackIndices(t *testing.T) {
	idx := []uint32{0, 1, 0xFFFF, 0x10000}
	narrow := packIndices(idx, false)
	if len(narrow) != 4*2 {
		t.Fatalf("narrow len %d, ждали %d", len(narrow), 4*2)
	}
	if narrow[0] != 0 || narrow[1] != 0 {
		t.Fatalf("idx0 narrow = %v, ждали 0,0", narrow[:2])
	}
	// 0xFFFF -> little-endian FF FF
	if narrow[4] != 0xFF || narrow[5] != 0xFF {
		t.Fatalf("idx2 narrow = %v, ждали FF FF", narrow[4:6])
	}
	wide := packIndices(idx, true)
	if len(wide) != 4*4 {
		t.Fatalf("wide len %d, ждали %d", len(wide), 4*4)
	}
	// idx2=0xFFFF -> FF FF 00 00; idx3=0x10000 -> 00 00 01 00 (little-endian)
	if wide[8] != 0xFF || wide[9] != 0xFF || wide[10] != 0x00 || wide[11] != 0x00 {
		t.Fatalf("idx2 wide = %v, ждали FF FF 00 00", wide[8:12])
	}
	if wide[12] != 0x00 || wide[13] != 0x00 || wide[14] != 0x01 || wide[15] != 0x00 {
		t.Fatalf("idx3 wide = %v, ждали 00 00 01 00", wide[12:16])
	}
}

func TestParseFaceIndex(t *testing.T) {
	if got := parseFaceIndex("1", 0, 10); got != 0 {
		t.Errorf("1 -> %d, ждали 0", got)
	}
	if got := parseFaceIndex("10", 0, 10); got != 9 {
		t.Errorf("10 -> %d, ждали 9", got)
	}
	if got := parseFaceIndex("-1", 0, 10); got != 9 {
		t.Errorf("-1 -> %d, ждали 9", got)
	}
}
