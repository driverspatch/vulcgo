// SPDX-License-Identifier: MIT
//
// astc_test - roundtrip: pack solid 4x4 -> decode -> сравнить цвет

package astc

import "testing"

func TestDecodeSolidRoundtrip(t *testing.T) {
	colors := []struct{ r, g, b, a uint8 }{
		{255, 0, 0, 255},
		{0, 128, 64, 255},
		{200, 200, 200, 128},
		{1, 2, 3, 4},
	}
	for _, c := range colors {
		blk := PackSolid4x4(c.r, c.g, c.b, c.a)
		out := make([]byte, 64)
		if err := Decode4x4(blk, out); err != nil {
			t.Fatalf("декод %v: %v", c, err)
		}
		for i := 0; i < 16; i++ {
			p := out[i*4:]
			if p[0] != c.r || p[1] != c.g || p[2] != c.b || p[3] != c.a {
				t.Fatalf("пиксель %d = %v, ждали %v", i, p[:4], [4]uint8{c.r, c.g, c.b, c.a})
			}
		}
	}
}
