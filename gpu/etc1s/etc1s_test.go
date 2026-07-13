// SPDX-License-Identifier: MIT
//
// etc1s_test - реальный декод ETC1S KTX2 (Basis Universal sample) в RGBA8

package etc1s

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTranscodeETC1SReal(t *testing.T) {
	// sample BasisLZ ETC1S, 512x768
	// источник: KhronosGroup/KTX-Software
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "kodim17_etc1s.ktx2"))
	if err != nil {
		t.Skipf("нет sample-файла: %v", err)
	}
	rgba, w, h, err := Transcode(data)
	if err != nil {
		t.Fatalf("транскод: %v", err)
	}
	if w != 512 || h != 768 {
		t.Fatalf("размер %dx%d, ждали 512x768", w, h)
	}
	if len(rgba) != 512*768*4 {
		t.Fatalf("выход %d байт, ждали %d", len(rgba), 512*768*4)
	}
	// изображение не пустое (не все пиксели нулевые)
	var nonzero int
	for i := 0; i < len(rgba); i += 4 {
		if rgba[i] != 0 || rgba[i+1] != 0 || rgba[i+2] != 0 {
			nonzero++
		}
	}
	if nonzero == 0 {
		t.Fatal("все пиксели чёрные, декод не удался")
	}
}
