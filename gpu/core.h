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
 * core.h - плоский C API GPU-ядра. Прячет Vulkan, VMA, shaderc и glfw.
 * Go пишет команды кадра в общий буфер, ядро разворачивает их в vkCmd*
 * одним вызовом gpu_submit, чтобы не платить cgo-налог за каждый draw.
 */
#ifndef VULCGO_CORE_H
#define VULCGO_CORE_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct gpu_device gpu_device;

/* handle-и ресурсов: непрозрачные 32-битные id, 0 = невалидный */
typedef uint32_t gpu_buffer;
typedef uint32_t gpu_texture;
typedef uint32_t gpu_sampler;
typedef uint32_t gpu_shader;
typedef uint32_t gpu_pipeline;
typedef uint32_t gpu_render_target;

/* коды результата */
enum {
	GPU_OK = 0,
	GPU_ERR_INIT = -1,
	GPU_ERR_WINDOW = -2,
	GPU_ERR_INSTANCE = -3,
	GPU_ERR_SURFACE = -4,
	GPU_ERR_DEVICE = -5,
	GPU_ERR_ALLOCATOR = -6,
	GPU_ERR_SWAPCHAIN = -7,
	GPU_ERR_RESOURCE = -8,
	GPU_ERR_SHADER = -9,
	GPU_ERR_PIPELINE = -10,
	GPU_ERR_SUBMIT = -11,
	GPU_ERR_LIMIT = -12
};

/* использование буфера (битовая маска) */
enum {
	GPU_BUF_VERTEX = 1 << 0,
	GPU_BUF_INDEX = 1 << 1,
	GPU_BUF_UNIFORM = 1 << 2,
	GPU_BUF_STORAGE = 1 << 3,
	GPU_BUF_TRANSFER_SRC = 1 << 4,
	GPU_BUF_TRANSFER_DST = 1 << 5
};

/* где живёт память ресурса */
enum {
	GPU_MEM_GPU = 0,     /* device-local, быстрый доступ GPU */
	GPU_MEM_CPU_TO_GPU = 1, /* host-visible, для стриминга апдейтов */
	GPU_MEM_GPU_TO_CPU = 2  /* readback */
};

/* формат текстуры (подмножество, расширяемо) */
enum {
	GPU_FMT_RGBA8_UNORM = 0,
	GPU_FMT_RGBA8_SRGB = 1,
	GPU_FMT_BGRA8_SRGB = 2,
	GPU_FMT_R8_UNORM = 3,
	GPU_FMT_RGBA16F = 4,
	GPU_FMT_RGBA32F = 5,
	GPU_FMT_DEPTH32F = 6,
	GPU_FMT_DEPTH24_S8 = 7
};

/* стадии шейдера */
enum {
	GPU_STAGE_VERTEX = 0,
	GPU_STAGE_FRAGMENT = 1,
	GPU_STAGE_COMPUTE = 2
};

struct gpu_config {
	int width;
	int height;
	const char *title;
	int validation;   /* 1 = слои валидации Vulkan */
	int vsync;        /* 1 = FIFO, 0 = mailbox если доступен */
	int msaa;         /* 1,2,4,8; 1 = выключено */
};

/* описание вершинного атрибута для пайплайна */
struct gpu_vertex_attr {
	uint32_t location;
	uint32_t offset;
	int format; /* GPU_FMT_* c плавающей интерпретацией */
	uint32_t instance; /* 1 = per-instance (instance rate), иначе per-vertex */
};

/* описание графического пайплайна */
struct gpu_pipeline_desc {
	gpu_shader vertex;
	gpu_shader fragment;
	uint32_t stride;                    /* размер вершины в байтах, 0 = без буфера */
	uint32_t instance_stride;           /* размер инстанса в байтах (instance rate) */
	const struct gpu_vertex_attr *attrs;
	uint32_t attr_count;
	int topology;      /* 0=triangles,1=triangle_strip,2=lines,3=points */
	int cull;          /* 0=none,1=back,2=front */
	int depth_test;    /* 1 = включить тест глубины */
	int depth_write;   /* 1 = писать глубину */
	int blend;         /* 0=выкл,1=alpha,2=add,3=premul */
	uint32_t push_size; /* размер push-констант в байтах */
};

/* лимиты физического устройства, нужны для корректной упаковки данных */
struct gpu_limits {
	uint32_t max_push_constants_size; /* <=128 на большинстве GPU */
	uint32_t max_image_dimension_2d;
	uint32_t max_color_attachments;
	uint32_t max_vertex_attributes;
	uint32_t max_vertex_bindings;
	uint32_t max_uniform_buffer_size;
	uint32_t min_uniform_buffer_offset_alignment;
	uint32_t max_sampler_anisotropy;
	uint32_t max_msaa_samples; /* 1,2,4,8 */
};

/* ---- жизненный цикл ---- */
gpu_device *gpu_create(struct gpu_config cfg, int *err);
void gpu_destroy(gpu_device *d);
const char *gpu_last_error(gpu_device *d);

/* ---- окно и события ---- */
int gpu_should_close(gpu_device *d);
void gpu_poll(void);
void gpu_framebuffer_size(gpu_device *d, int *w, int *h);
double gpu_time(void);

/* лимиты физического устройства */
void gpu_get_limits(gpu_device *d, struct gpu_limits *out);

/* ---- ввод ---- */
/* клавиатура: GLFW_KEY_* из glfw3.h */
int gpu_key_down(gpu_device *d, int key);
/* мышь: позиция в пикселях фреймбуфера (y сверху вниз) */
void gpu_mouse_pos(gpu_device *d, double *x, double *y);
int gpu_mouse_down(gpu_device *d, int button); /* 0=left,1=right,2=middle */
double gpu_mouse_wheel(gpu_device *d); /* накопленный сдвиг колеса с прошлого poll */
void gpu_set_input_mode(gpu_device *d, int mode, int value); /* GLFW_CURSOR и т.п. */

/* ---- ресурсы ---- */
gpu_buffer gpu_buffer_create(gpu_device *d, uint64_t size, int usage, int mem);
void gpu_buffer_destroy(gpu_device *d, gpu_buffer b);
/* загрузка данных в буфер (через staging для GPU-памяти) */
int gpu_buffer_upload(gpu_device *d, gpu_buffer b, uint64_t off, const void *data, uint64_t size);
/* прямой маппинг host-visible буфера, NULL если не мапится */
void *gpu_buffer_map(gpu_device *d, gpu_buffer b);
void gpu_buffer_unmap(gpu_device *d, gpu_buffer b);
/* читает буфер в CPU-память через staging. out_size - размер out
 * возвращает 0 при успехе, отрицательный код при ошибке. */
int gpu_buffer_read(gpu_device *d, gpu_buffer b, uint64_t off, uint64_t size, void *out, uint64_t out_size);

gpu_texture gpu_texture_create(gpu_device *d, uint32_t w, uint32_t h, int format, int mips);
void gpu_texture_destroy(gpu_device *d, gpu_texture t);
/* загрузка пикселей (RGBA8 и т.п.), генерит мипы если mips>1 */
int gpu_texture_upload(gpu_device *d, gpu_texture t, const void *pixels, uint64_t size);

/* загрузка конкретного mip-уровня (level>0) без генерации цепочки */
int gpu_texture_upload_mip(gpu_device *d, gpu_texture t, uint32_t level, const void *pixels, uint64_t size);

/* создаёт сэмплер. filter_linear - линейная фильтрация, repeat - wrap
 * anisotropy - макс. степень анизотропии (0 = выключено). compare - режим
 * compare для depth/shadow (0 = выключено, иначе VK_COMPARE_OP_*). */
gpu_sampler gpu_sampler_create(gpu_device *d, int filter_linear, int repeat,
    int mips, uint32_t anisotropy, int compare);
void gpu_sampler_destroy(gpu_device *d, gpu_sampler s);

/* ---- шейдеры ---- */
/* компиляция GLSL в SPIR-V через shaderc в рантайме */
gpu_shader gpu_shader_glsl(gpu_device *d, int stage, const char *src, const char *name);
/* готовый SPIR-V */
gpu_shader gpu_shader_spirv(gpu_device *d, const uint32_t *code, uint64_t words);
void gpu_shader_destroy(gpu_device *d, gpu_shader s);

/* ---- пайплайны ---- */
gpu_pipeline gpu_pipeline_create(gpu_device *d, struct gpu_pipeline_desc desc);
void gpu_pipeline_destroy(gpu_device *d, gpu_pipeline p);

/* ---- offscreen render targets ---- */
/* создаёт color-текстуру, depth, render pass и framebuffer
 * color-текстуру можно семплировать как gpu_texture после TextureBarrier. */
gpu_render_target gpu_render_target_create(gpu_device *d, uint32_t w, uint32_t h,
    int format, int depth);
void gpu_render_target_destroy(gpu_device *d, gpu_render_target t);
/* возвращает gpu_texture, соответствующий color-вложению таргета */
gpu_texture gpu_render_target_color(gpu_device *d, gpu_render_target t);

/* depth-only render target (shadow map). color не создаётся. Таргет
 * используется как depth attachment, затем семплируется через Depth(). */
gpu_render_target gpu_depth_target_create(gpu_device *d, uint32_t w, uint32_t h, int format);
/* возвращает gpu_texture, соответствующий depth-вложению таргета */
gpu_texture gpu_render_target_depth(gpu_device *d, gpu_render_target t);

/* ---- compute ---- */
/* создаёт compute-пайплайн. storage_bindings - число storage-буферов
 * (binding 0..n-1, read-write). binding n = push uniform. */
gpu_pipeline gpu_compute_create(gpu_device *d, gpu_shader cs,
    uint32_t storage_bindings, uint32_t push_size);

/* ---- кадр и command batching ----
 * gpu_begin_frame готовит swapchain-образ (сам пересоздаёт при resize).
 * Go заполняет плоский буфер команд и отдаёт его gpu_submit, который
 * разворачивает всё в один command buffer. gpu_end_frame презентит.
 *
 * auto_pass: если 1, ядро само открывает render pass в начале и ждёт
 * графику. Если 0, pass управляется командами CMD_BEGIN_PASS/CMD_END_PASS
 * (нужно для compute между пассами или мульти-пасса).
 */
int gpu_begin_frame_ex(gpu_device *d, int auto_pass);

static inline int
gpu_begin_frame(gpu_device *d)
{
	return gpu_begin_frame_ex(d, 1);
}
/* cmd - плоский поток команд, len - длина в байтах
 * data - вспомогательный блоб (push-константы и inline-данные). */
int gpu_submit(gpu_device *d, const void *cmd, uint64_t len, const void *data, uint64_t data_len);
int gpu_end_frame(gpu_device *d);
void gpu_wait_idle(gpu_device *d);

/* цвет очистки следующего begin_frame */
void gpu_set_clear(gpu_device *d, float r, float g, float b, float a);
/* глубина очистки следующего begin_frame (по умолчанию 1.0) */
void gpu_set_clear_depth(gpu_device *d, float depth);

/* отладочное имя объекта для профайлеров (RenderDoc/NSight). тип совпадает
 * с VkObjectType (например 6=buffer,7=image,18=pipeline,21=descriptorSet).
 * работает только при включённых слоях валидации/debug utils. */
void gpu_set_object_name(gpu_device *d, uint32_t type, uint64_t handle, const char *name);

#ifdef __cplusplus
}
#endif

#endif
