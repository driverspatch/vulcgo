/*
 * SPDX-License-Identifier: MIT
 *
 * vulcgo - Vulkan rendering library for Go.
 *
 * Project:  vulcgo
 * Homepage: https://project-fe.dev
 * Author:   c0redev <https://unitdev.run>
 * License:  MIT (see LICENSE)
 *
 * cmd.h - формат командного потока кадра. Go пишет плотный поток этих
 * структур, ядро в core.cpp разворачивает их в vkCmd*. Общий контракт,
 * поэтому раскладка полей фиксирована и не должна меняться незаметно.
 */
#ifndef VULCGO_CMD_H
#define VULCGO_CMD_H

#include <stdint.h>

enum {
	CMD_BIND_PIPELINE = 1,
	CMD_BIND_VERTEX = 2,
	CMD_BIND_INDEX = 3,
	CMD_BIND_TEXTURE = 4,
	CMD_BIND_UNIFORM = 5,
	CMD_PUSH_CONSTANTS = 6,
	CMD_SET_VIEWPORT = 7,
	CMD_SET_SCISSOR = 8,
	CMD_DRAW = 9,
	CMD_DRAW_INDEXED = 10,
	CMD_DISPATCH = 11,
	CMD_BIND_STORAGE = 12,
	CMD_BIND_JOINTS = 18,
	CMD_BEGIN_COMPUTE = 13,
	CMD_BEGIN_PASS = 14,
	CMD_END_PASS = 15,
	CMD_TEXTURE_BARRIER = 16,
	CMD_BUFFER_BARRIER = 17
};

/* каждая команда содержит op и фиксированный payload
 * поток плотный, выравнивание 4 байта. */
struct cmd_bind_pipeline { uint32_t op; uint32_t pipeline; };
struct cmd_bind_vertex   { uint32_t op; uint32_t buffer; uint32_t slot; uint32_t _pad; uint64_t offset; };
struct cmd_bind_index    { uint32_t op; uint32_t buffer; uint64_t offset; uint32_t wide; uint32_t _pad; };
struct cmd_bind_texture  { uint32_t op; uint32_t binding; uint32_t texture; uint32_t sampler; };
struct cmd_bind_uniform  { uint32_t op; uint32_t binding; uint32_t buffer; uint32_t _pad; uint64_t offset; uint64_t size; };
struct cmd_push          { uint32_t op; uint32_t offset; uint32_t size; uint32_t data_off; };
struct cmd_viewport      { uint32_t op; float x; float y; float w; float h; float min_depth; float max_depth; };
struct cmd_scissor       { uint32_t op; int32_t x; int32_t y; uint32_t w; uint32_t h; };
struct cmd_draw          { uint32_t op; uint32_t vertex_count; uint32_t instance_count; uint32_t first_vertex; uint32_t first_instance; };
struct cmd_draw_indexed  { uint32_t op; uint32_t index_count; uint32_t instance_count; uint32_t first_index; int32_t vertex_offset; uint32_t first_instance; };
struct cmd_dispatch      { uint32_t op; uint32_t groups_x; uint32_t groups_y; uint32_t groups_z; };
struct cmd_bind_storage  { uint32_t op; uint32_t binding; uint32_t buffer; uint32_t _pad; uint64_t offset; uint64_t size; };
struct cmd_bind_joints  { uint32_t op; uint32_t buffer; uint32_t _pad0; uint32_t _pad1; };
struct cmd_begin_compute { uint32_t op; };
struct cmd_begin_pass   { uint32_t op; uint32_t target; };
struct cmd_end_pass     { uint32_t op; };
/* from/to - целевые layout-ы (0=undefined,1=transfer_dst,2=shader_read,3=color_attachment) */
struct cmd_texture_barrier { uint32_t op; uint32_t texture; uint32_t from; uint32_t to; };
/* барьер буфера: src/dst - маска доступа (1=storage,2=vertex,4=uniform) */
struct cmd_buffer_barrier { uint32_t op; uint32_t buffer; uint32_t src_access; uint32_t dst_access; };

#endif
