// SPDX-License-Identifier: MIT
//
// обёртка декодирования ASTC блока 4x4

#include <cstring>
#include <cassert>
#include <climits>
#include <limits>
#include <string>
#include <cstdarg>
#include <cinttypes>
#include "astc_wrap.h"
#include "basisu_containers.h"
#ifndef BASISU_NOTE_UNUSED
#define BASISU_NOTE_UNUSED(x) (void)(x)
#endif
#define BASISU_CONTAINERS_IMPLEMENTATION
#include "basisu_containers_impl.h"
#define BASISU_ASTC_HELPERS_IMPLEMENTATION
#include "basisu_astc_helpers.h"

using namespace astc_helpers;

int vulcgo_astc_decode_4x4(const void *block, void *rgba_out) {
	init_tables();
	log_astc_block log_blk;
	if (!unpack_block(block, log_blk, 4, 4, true)) {
		return 1;
	}
	// LDR8 даёт 32 бит на пиксель
	if (!decode_block(log_blk, rgba_out, 4, 4, cDecodeModeLDR8)) {
		return 2;
	}
	return 0;
}

void vulcgo_astc_pack_solid_4x4(uint8_t r, uint8_t g, uint8_t b, uint8_t a, void *block_out) {
	init_tables();
	astc_block blk;
	pack_void_extent_ldr(blk, (uint16_t)((r << 8) | r), (uint16_t)((g << 8) | g),
		(uint16_t)((b << 8) | b), (uint16_t)((a << 8) | a));
	memcpy(block_out, blk.m_vals, sizeof(blk.m_vals));
}
