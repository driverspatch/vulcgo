/* SPDX-License-Identifier: MIT */
/* ETC1S KTX2 -> RGBA8 через basist::ktx2_transcoder */
/* символы basis скрыты (-fvisibility=hidden), чтобы не конфликтовать с gpu/astc */

#include <cstdlib>
#include <cstring>
#include "etc1s_wrap.h"

#define BASISD_SUPPORT_KTX2_ZSTD 0
#define BASISU_TRANSCODER_IMPLEMENTATION
#include "basisu_transcoder.h"
#include "basisu_transcoder.cpp"

using namespace basist;

extern "C" __attribute__((visibility("default"))) int
vulcgo_etc1s_transcode(const uint8_t *ktx2, size_t len,
    uint8_t **out_rgba, int *out_w, int *out_h)
{
	if (!ktx2 || len == 0 || !out_rgba || !out_w || !out_h) {
		return -1;
	}

	basisu_transcoder_init();

	ktx2_transcoder tc;
	if (!tc.init(ktx2, static_cast<uint32_t>(len))) {
		return -2;
	}
	if (!tc.start_transcoding()) {
		return -3;
	}

	ktx2_image_level_info info;
	if (!tc.get_image_level_info(info, 0, 0, 0)) {
		return -4;
	}

	const uint32_t w = info.m_orig_width;
	const uint32_t h = info.m_orig_height;
	if (w == 0 || h == 0) {
		return -5;
	}

	const uint32_t sz = w * h * 4;
	uint8_t *buf = static_cast<uint8_t *>(malloc(sz));
	if (!buf) {
		return -6;
	}

	/* cTFRGBA32: несжатый растр, буфер в пикселях = w*h */
	uint32_t flags = 0;
	if (tc.is_etc1s()) flags |= 0;
	if (!tc.transcode_image_level(0, 0, 0, buf, w * h,
	        transcoder_texture_format::cTFRGBA32, flags, w, 0)) {
		free(buf);
		return -7;
	}

	*out_rgba = buf;
	*out_w = static_cast<int>(w);
	*out_h = static_cast<int>(h);
	return 0;
}
