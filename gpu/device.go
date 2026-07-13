// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// device.go - обёртка над C-ядром. Device владеет окном, Vulkan-девайсом
// и всеми ресурсами. Один cgo-вызов gpu_submit разворачивает поток команд
// кадра в vkCmd*, поэтому горячий путь не платит cgo-налог за каждый draw

package gpu

/*
#cgo CXXFLAGS: -std=c++17 -I${SRCDIR} -I${SRCDIR}/../third_party/vma -I${SRCDIR}/../third_party/stb -Wno-unused-parameter -Wno-missing-field-initializers
#cgo pkg-config: vulkan glfw3
#cgo LDFLAGS: -lshaderc_shared
#include <stdlib.h>
#include "core.h"
*/
import "C"

import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

func init() {
	// glfw и present обязаны жить на одном потоке ОС
	runtime.LockOSThread()
}

// Config задаёт параметры окна и рендер-контекста
type Config struct {
	Width      int
	Height     int
	Title      string
	Validation bool // слои валидации Vulkan, только для разработки
	VSync      bool // FIFO при true, mailbox при false если доступен
	MSAA       int  // 1,2,4,8; 1 = выключено
}

// Device, рендер-контекст под управлением. Не потокобезопасен: используй из той же горутины, где создан
type Device struct {
	ptr      *C.gpu_device
	cfg      Config
	enc      *Encoder
	whiteTex atomic.Pointer[Texture]
	closed   bool
	once     sync.Once
}

// New инициализирует окно, Vulkan instance, device, swapchain и ресурсы
// Дефолты: Width=1280, Height=720, MSAA=1. Всегда используй defer dev.Close()
func New(cfg Config) (*Device, error) {
	if cfg.Width <= 0 {
		cfg.Width = 1280
	}
	if cfg.Height <= 0 {
		cfg.Height = 720
	}
	if cfg.MSAA <= 0 {
		cfg.MSAA = 1
	}

	title := C.CString(cfg.Title)
	defer C.free(unsafe.Pointer(title))

	cc := C.struct_gpu_config{
		width:      C.int(cfg.Width),
		height:     C.int(cfg.Height),
		title:      title,
		validation: b2i(cfg.Validation),
		vsync:      b2i(cfg.VSync),
		msaa:       C.int(cfg.MSAA),
	}

	var errc C.int
	ptr := C.gpu_create(cc, &errc)
	if ptr == nil {
		return nil, errFromCode(Code(errc), "")
	}
	if Code(errc) != CodeOK {
		msg := C.GoString(C.gpu_last_error(ptr))
		C.gpu_destroy(ptr)
		return nil, errFromCode(Code(errc), msg)
	}

	d := &Device{ptr: ptr, cfg: cfg}
	d.enc = newEncoder(d)
	return d, nil
}

// Close освобождает все ресурсы и окно. Идемпотентен, безопасен для повторного вызова
func (d *Device) Close() {
	d.once.Do(func() {
		if d.ptr != nil {
			C.gpu_destroy(d.ptr)
			d.ptr = nil
		}
		d.closed = true
	})
}

// ShouldClose сообщает, запросил ли пользователь закрытие окна
func (d *Device) ShouldClose() bool {
	return C.gpu_should_close(d.ptr) != 0
}

// Poll обрабатывает события окна. Вызывай раз за кадр
func (d *Device) Poll() {
	C.gpu_poll()
}

// FramebufferSize возвращает текущий размер фреймбуфера в пикселях
func (d *Device) FramebufferSize() (w, h int) {
	var cw, ch C.int
	C.gpu_framebuffer_size(d.ptr, &cw, &ch)
	return int(cw), int(ch)
}

// Time возвращает время в секундах с инициализации glfw
func (d *Device) Time() float64 {
	return float64(C.gpu_time())
}

// SetClear задаёт цвет очистки следующего Begin
func (d *Device) SetClear(r, g, b, a float32) {
	C.gpu_set_clear(d.ptr, C.float(r), C.float(g), C.float(b), C.float(a))
}

// SetClearDepth задаёт значение глубины очистки (по умолчанию 1.0)
func (d *Device) SetClearDepth(depth float32) {
	C.gpu_set_clear_depth(d.ptr, C.float(depth))
}

// Limits описывает ограничения физического устройства
type Limits struct {
	MaxPushConstantsSize        uint32
	MaxImageDimension2D         uint32
	MaxColorAttachments         uint32
	MaxVertexAttributes         uint32
	MaxVertexBindings           uint32
	MaxUniformBufferRange       uint32
	MinUniformBufferOffsetAlign uint32
	MaxSamplerAnisotropy        uint32
	MaxMSAASamples              uint32
}

// GetLimits возвращает лимиты устройства. Нужны для корректной упаковки
// push-констант и выравнивания uniform-буферов
func (d *Device) GetLimits() Limits {
	var l C.struct_gpu_limits
	C.gpu_get_limits(d.ptr, &l)
	return Limits{
		MaxPushConstantsSize:        uint32(l.max_push_constants_size),
		MaxImageDimension2D:         uint32(l.max_image_dimension_2d),
		MaxColorAttachments:         uint32(l.max_color_attachments),
		MaxVertexAttributes:         uint32(l.max_vertex_attributes),
		MaxVertexBindings:           uint32(l.max_vertex_bindings),
		MaxUniformBufferRange:       uint32(l.max_uniform_buffer_size),
		MinUniformBufferOffsetAlign: uint32(l.min_uniform_buffer_offset_alignment),
		MaxSamplerAnisotropy:        uint32(l.max_sampler_anisotropy),
		MaxMSAASamples:              uint32(l.max_msaa_samples),
	}
}

// KeyDown возвращает состояние клавиши (GLFW-коды, например gpu.KeyEscape)
func (d *Device) KeyDown(key int) bool {
	return C.gpu_key_down(d.ptr, C.int(key)) != 0
}

// MousePos возвращает позицию мыши в пикселях фреймбуфера
func (d *Device) MousePos() (x, y float64) {
	var cx, cy C.double
	C.gpu_mouse_pos(d.ptr, &cx, &cy)
	return float64(cx), float64(cy)
}

// MouseDown возвращает состояние кнопки мыши (0=левая,1=правая,2=средняя)
func (d *Device) MouseDown(button int) bool {
	return C.gpu_mouse_down(d.ptr, C.int(button)) != 0
}

// MouseWheel возвращает накопленный сдвиг колеса со времени прошлого Poll
func (d *Device) MouseWheel() float64 {
	return float64(C.gpu_mouse_wheel(d.ptr))
}

// SetInputMode настраивает режим ввода GLFW (например gpu.CursorDisabled)
func (d *Device) SetInputMode(mode, value int) {
	C.gpu_set_input_mode(d.ptr, C.int(mode), C.int(value))
}

// ObjectType - тип Vulkan-объекта для отладочных имён (совпадает с VkObjectType)
type ObjectType int

const (
	ObjBuffer        ObjectType = 6
	ObjImage         ObjectType = 7
	ObjPipeline      ObjectType = 18
	ObjDescriptorSet ObjectType = 21
	ObjRenderPass    ObjectType = 19
	ObjFramebuffer   ObjectType = 20
	ObjSampler       ObjectType = 11
	ObjShaderModule  ObjectType = 15
)

// setObjectName задаёт отладочное имя объекта для профайлеров
// (RenderDoc/NSight). Работает при включённых слоях валидации/debug utils
func (d *Device) SetObjectName(t ObjectType, handle uint64, name string) {
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	C.gpu_set_object_name(d.ptr, C.uint32_t(t), C.uint64_t(handle), cs)
}

// WaitIdle блокирует до простоя устройства. Нужно перед разрушением ресурсов
func (d *Device) WaitIdle() {
	C.gpu_wait_idle(d.ptr)
}

// WhiteTexture возвращает 1x1 белую текстуру-заглушку. Создаётся лениво
// и живёт весь срок устройства. Для материалов без своей текстуры
func (d *Device) WhiteTexture() *Texture {
	t := d.whiteTex.Load()
	if t != nil {
		return t
	}
	tex, err := d.NewTexture(1, 1, FormatRGBA8Srgb, 1)
	if err != nil {
		return nil
	}
	if err := tex.Upload([]byte{0xff, 0xff, 0xff, 0xff}); err != nil {
		tex.Destroy()
		return nil
	}
	d.whiteTex.Store(tex)
	return tex
}

func (d *Device) lastError() string {
	return C.GoString(C.gpu_last_error(d.ptr))
}

func b2i(v bool) C.int {
	if v {
		return 1
	}
	return 0
}
