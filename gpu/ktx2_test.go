// SPDX-License-Identifier: MIT
//
// ktx2_test - roundtrip: строим KTX2 с ZSTD-сжатыми UASTC-блоками,
// декодируем и сверяем цвета. GPU-устройство не нужно (проверяем транскод)

package gpu

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/org-fe/vulcgo/gpu/astc"
	"github.com/org-fe/vulcgo/gpu/etc1s"
)

// makeKTX2 собирает KTX2: сплошной цвет, блоки ASTC 4x4, ZSTD-суперкомпрессия
func makeKTX2(t *testing.T, w, h int, r, g, b, a uint8) []byte {
	t.Helper()
	bx := (w + 3) / 4
	by := (h + 3) / 4
	raw := make([]byte, bx*by*16)
	for i := 0; i < bx*by; i++ {
		blk := astc.PackSolid4x4(r, g, b, a)
		copy(raw[i*16:(i+1)*16], blk[:])
	}
	zc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	compressed := zc.EncodeAll(raw, make([]byte, 0, len(raw)))
	zc.Close()

	var buf bytes.Buffer
	buf.WriteString(ktx2Magic)
	put32 := func(v uint32) { var x [4]byte; binary.LittleEndian.PutUint32(x[:], v); buf.Write(x[:]) }
	// 13 uint32 заголовка
	put32(0)         // vkFormat (Basis)
	put32(1)         // typeSize
	put32(uint32(w)) // pixelWidth
	put32(uint32(h)) // pixelHeight
	put32(0)         // pixelDepth
	put32(0)         // layerCount
	put32(1)         // faceCount
	put32(1)         // levelCount
	put32(2)         // supercompression = ZSTD
	put32(0)         // dfdByteOffset
	put32(0)         // dfdByteLength
	put32(0)         // kvdByteOffset
	put32(0)         // kvdByteLength
	put64 := func(v uint64) { var x [8]byte; binary.LittleEndian.PutUint64(x[:], v); buf.Write(x[:]) }
	put64(0) // sgdByteOffset
	put64(0) // sgdByteLength
	put32(1) // levelCount (повтор в теле)

	dataOff := uint64(buf.Len()) + 24 // сразу после 24 байт индекса уровня
	put64(dataOff)
	put64(uint64(len(compressed)))
	put64(uint64(len(raw)))
	buf.Write(compressed)
	return buf.Bytes()
}

func TestKTX2ZstdUASTCRoundtrip(t *testing.T) {
	cases := []struct {
		w, h       int
		r, g, b, a uint8
	}{
		{4, 4, 255, 0, 0, 255},
		{8, 4, 0, 128, 64, 255},
		{7, 5, 200, 200, 200, 128}, // некратные размеры
		{10, 1, 10, 20, 30, 40},
	}
	for _, c := range cases {
		data := makeKTX2(t, c.w, c.h, c.r, c.g, c.b, c.a)
		// декод без GPU: размеры берём из заголовка (как в реальном пути),
		// чтобы парсер размеров тоже проверялся
		rgba, err := transcodeFromKTX2(t, data)
		if err != nil {
			t.Fatalf("w=%d h=%d: %v", c.w, c.h, err)
		}
		for i := 0; i < c.w*c.h; i++ {
			p := rgba[i*4:]
			if p[0] != c.r || p[1] != c.g || p[2] != c.b || p[3] != c.a {
				t.Fatalf("w=%d h=%d пиксель %d = %v, ждали %v", c.w, c.h, i, p[:4], [4]uint8{c.r, c.g, c.b, c.a})
			}
		}
	}
}

// transcodeFromKTX2 парсит заголовок и транскодит базовый уровень без GPU
// Размеры берутся из заголовка, как в реальном decodeKTX2
func transcodeFromKTX2(t *testing.T, data []byte) ([]byte, error) {
	t.Helper()
	if string(data[:12]) != ktx2Magic {
		t.Fatal("сигнатура")
	}
	hdr := parseKTX2Header(data[12 : 12+68])
	if hdr.PixelWidth == 0 || hdr.PixelHeight == 0 {
		t.Fatal("заголовок: нулевой размер")
	}
	levelPos := 12 + 68 + 4
	var lv ktx2Level
	lv.byteOffset = binary.LittleEndian.Uint64(data[levelPos : levelPos+8])
	lv.byteLength = binary.LittleEndian.Uint64(data[levelPos+8 : levelPos+16])
	lv.uncompressedByteLength = binary.LittleEndian.Uint64(data[levelPos+16 : levelPos+24])
	raw := data[lv.byteOffset : lv.byteOffset+lv.byteLength]
	dec, err := superDecompress(hdr.Supercompression, raw, int(lv.uncompressedByteLength))
	if err != nil {
		return nil, err
	}
	return transcodeUASTC(dec, int(hdr.PixelWidth), int(hdr.PixelHeight))
}

// TestKTX2ETC1SHeader проверяет, что реальный BasisLZ (ETC1S, scheme 1) KTX2
// Парсится как supercompression=1 и транскодится в RGBA8
func TestKTX2ETC1SHeader(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "testdata", "kodim17_etc1s.ktx2"))
	if err != nil {
		t.Skipf("нет sample-файла: %v", err)
	}
	if string(data[:12]) != ktx2Magic {
		t.Fatal("не KTX2-сигнатура")
	}
	hdr := parseKTX2Header(data[12 : 12+68])
	if hdr.Supercompression != 1 {
		t.Fatalf("scheme=%d, ждали 1 (ETC1S/BasisLZ)", hdr.Supercompression)
	}
	if hdr.VkFormat != 0 {
		t.Fatalf("vkFormat=%d, ждали 0 (Basis)", hdr.VkFormat)
	}
	// транскод без GPU
	rgba, w, h, err := etc1s.Transcode(data)
	if err != nil {
		t.Fatalf("транскод: %v", err)
	}
	if w != 512 || h != 768 {
		t.Fatalf("размер %dx%d, ждали 512x768", w, h)
	}
	if len(rgba) != 512*768*4 {
		t.Fatalf("выход %d байт, ждали %d", len(rgba), 512*768*4)
	}
}
