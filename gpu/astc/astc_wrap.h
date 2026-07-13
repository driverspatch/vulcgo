// SPDX-License-Identifier: MIT
//
// Тонкая C++-обёртка над basisu_astc_helpers.h: декод одного ASTC-блока
// 4x4 из UASTC в 16 RGBA8 текселей

#ifndef VULCGO_ASTC_WRAP_H
#define VULCGO_ASTC_WRAP_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// декодирует ASTC блок 4x4 в RGBA8
// возвращает 0 при успехе
int vulcgo_astc_decode_4x4(const void *block, void *rgba_out);

// пакует сплошной LDR блок 4x4 для тестов
void vulcgo_astc_pack_solid_4x4(uint8_t r, uint8_t g, uint8_t b, uint8_t a, void *block_out);

#ifdef __cplusplus
}
#endif

#endif
