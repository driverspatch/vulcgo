/* SPDX-License-Identifier: MIT */
/* cpu-транскод ETC1S (KTX2 sc 1) в RGBA8, обёртка над Basis Universal */

#ifndef VULCGO_ETC1S_WRAP_H
#define VULCGO_ETC1S_WRAP_H

#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

/* декодирует ETC1S KTX2 в RGBA8, R первый байт, A последний */
/* при успехе: 0 и *out_rgba = malloc(w*h*4), вызывающий free() */
/* при ошибке: <0 и *out_rgba = NULL */
int vulcgo_etc1s_transcode(const uint8_t *ktx2, size_t len,
    uint8_t **out_rgba, int *out_w, int *out_h);

#ifdef __cplusplus
}
#endif

#endif
