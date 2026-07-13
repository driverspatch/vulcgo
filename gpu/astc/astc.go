// SPDX-License-Identifier: MIT
//
// astc - декодер ASTC 4x4 LDR блоков (UASTC) в RGBA8
//
// Использует вендоренный однофайловый декодер Binomial basis_universal
// (third_party/astc) через cgo. Нужен для транскода UASTC-текстур KTX2
// в обычный RGBA8, который понимает GPU-ядро

package astc

/*
#cgo CXXFLAGS: -std=c++17 -I${SRCDIR}/../../third_party/astc -Wno-unused-parameter -Wno-missing-field-initializers
#include "astc_wrap.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// PackSolid4x4 пакует сплошной ASTC-блок 4x4 заданного цвета RGBA8
func PackSolid4x4(r, g, b, a uint8) [16]byte {
	var blk [16]byte
	C.vulcgo_astc_pack_solid_4x4(C.uint8_t(r), C.uint8_t(g), C.uint8_t(b), C.uint8_t(a), unsafe.Pointer(&blk[0]))
	return blk
}

// Decode4x4 декодирует один 16-байтный ASTC-блок 4x4 в 64 байта RGBA8
// (построчно, 4 пикселя на строку). out должен вмещать 64 байта
func Decode4x4(block [16]byte, out []byte) error {
	if len(out) < 64 {
		return fmt.Errorf("astc: out должен вмещать 64 байта, дано %d", len(out))
	}
	r := C.vulcgo_astc_decode_4x4(unsafe.Pointer(&block[0]), unsafe.Pointer(&out[0]))
	if r != 0 {
		return fmt.Errorf("astc: ошибка декода блока (код %d)", int(r))
	}
	return nil
}
