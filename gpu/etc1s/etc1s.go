// SPDX-License-Identifier: MIT
//
// etc1s - CPU-транскодер ETC1S KTX2 (supercompression scheme 1) в RGBA8
//
// использует вендоренный Basis Universal transcoder (third_party/etc1s)
// через cgo. только декод в []byte, без GPU

package etc1s

/*
#cgo CXXFLAGS: -std=c++17 -I${SRCDIR}/../../third_party/etc1s -fno-strict-aliasing -DBASISD_SUPPORT_KTX2_ZSTD=0 -Wno-unused-parameter -Wno-missing-field-initializers
#cgo LDFLAGS: -Wl,--allow-multiple-definition
#include <stdlib.h>
#include "etc1s_wrap.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Transcode декодирует ETC1S KTX2 (scheme 1) в RGBA8
// Data: весь KTX2-файл целиком, transcoder сам парсит заголовок и уровни
// Возвращает пиксели построчно (R первый байт, A последний), w, h и ошибку
func Transcode(data []byte) (rgba []byte, w, h int, err error) {
	if len(data) == 0 {
		return nil, 0, 0, fmt.Errorf("etc1s: пустые данные")
	}
	var out *C.uint8_t
	var cw, ch C.int
	r := C.vulcgo_etc1s_transcode(
		(*C.uint8_t)(unsafe.Pointer(&data[0])),
		C.size_t(len(data)),
		&out, &cw, &ch,
	)
	if r != 0 {
		return nil, 0, 0, fmt.Errorf("etc1s: транскод не удался (код %d)", int(r))
	}
	n := int(cw) * int(ch) * 4
	rb := C.GoBytes(unsafe.Pointer(out), C.int(n))
	C.free(unsafe.Pointer(out))
	return rb, int(cw), int(ch), nil
}
