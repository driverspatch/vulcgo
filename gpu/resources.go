// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// resources.go - обёртки над GPU ресурсами
// буферы, текстуры, сэмплеры, шейдеры, пайплайны
// все хранят непрозрачный id ядра

package gpu

/*
#include <stdlib.h>
#include "core.h"
*/
import "C"

import (
	"encoding/binary"
	"math"
	"runtime"
	"unsafe"
)

// PackF32 упаковывает []float32 в little endian для upload
func PackF32(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

// BufferUsage битовые флаги использования буфера
type BufferUsage int

const (
	BufferVertex      BufferUsage = 1 << 0
	BufferIndex       BufferUsage = 1 << 1
	BufferUniform     BufferUsage = 1 << 2
	BufferStorage     BufferUsage = 1 << 3
	BufferTransferSrc BufferUsage = 1 << 4
	BufferTransferDst BufferUsage = 1 << 5
)

// ComputePipeline описывает compute пайплайн
type ComputePipeline struct {
	Shader          *Shader
	StorageBindings uint32
	PushSize        uint32
}

// MemKind где лежит память ресурса
type MemKind int

const (
	MemGPU      MemKind = 0
	MemCPUToGPU MemKind = 1
	MemGPUToCPU MemKind = 2
)

// Format формат текстуры
type Format int

const (
	FormatRGBA8Unorm Format = 0
	FormatRGBA8Srgb  Format = 1
	FormatBGRA8Srgb  Format = 2
	FormatR8Unorm    Format = 3
	FormatRGBA16F    Format = 4
	FormatRGBA32F    Format = 5
	FormatDepth32F   Format = 6
	FormatDepth24S8  Format = 7
)

// AttrFormat интерпретация вершинного атрибута
type AttrFormat int

const (
	AttrFloat  AttrFormat = 0
	AttrVec2   AttrFormat = 1
	AttrVec3   AttrFormat = 2
	AttrVec4   AttrFormat = 3
	AttrColor8 AttrFormat = 4
)

// Stage стадия шейдера
type Stage int

const (
	StageVertex   Stage = 0
	StageFragment Stage = 1
	StageCompute  Stage = 2
)

// Topology тип примитивов
type Topology int

const (
	TopologyTriangles     Topology = 0
	TopologyTriangleStrip Topology = 1
	TopologyLines         Topology = 2
	TopologyPoints        Topology = 3
)

// Cull режим отсечения
type Cull int

const (
	CullNone  Cull = 0
	CullBack  Cull = 1
	CullFront Cull = 2
)

// Blend режим смешивания
type Blend int

const (
	BlendNone   Blend = 0
	BlendAlpha  Blend = 1
	BlendAdd    Blend = 2
	BlendPremul Blend = 3
)

// BufferAccess маска для BufferBarrier
type BufferAccess int

const (
	AccessStorage BufferAccess = 1
	AccessVertex  BufferAccess = 2
	AccessUniform BufferAccess = 4
	AccessHost    BufferAccess = 8
)

// CompareOp операция сравнения
type CompareOp int

const (
	CompareNever   CompareOp = 0
	CompareLess    CompareOp = 1
	CompareEqual   CompareOp = 2
	CompareLEqual  CompareOp = 3
	CompareGreater CompareOp = 4
	CompareNEqual  CompareOp = 5
	CompareGEqual  CompareOp = 6
	CompareAlways  CompareOp = 7
)

// Buffer GPU буфер
type Buffer struct {
	d  *Device
	id C.gpu_buffer
}

// Texture GPU текстура
type Texture struct {
	d  *Device
	id C.gpu_texture
	w  uint32
	h  uint32
}

// Sampler сэмплер
type Sampler struct {
	d  *Device
	id C.gpu_sampler
}

// Shader скомпилированный шейдер
type Shader struct {
	d  *Device
	id C.gpu_shader
}

// Pipeline графический или compute пайплайн
type Pipeline struct {
	d  *Device
	id C.gpu_pipeline
}

// NewBuffer создаёт буфер заданного размера, назначения и вида памяти
func (d *Device) NewBuffer(size uint64, usage BufferUsage, mem MemKind) (*Buffer, error) {
	id := C.gpu_buffer_create(d.ptr, C.uint64_t(size), C.int(usage), C.int(mem))
	if id == 0 {
		return nil, errFromCode(CodeResource, d.lastError())
	}
	return &Buffer{d: d, id: id}, nil
}

// Upload загружает данные в буфер. Для GPU-памяти идёт через staging
func (b *Buffer) Upload(off uint64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	rc := C.gpu_buffer_upload(b.d.ptr, b.id, C.uint64_t(off),
		unsafe.Pointer(&data[0]), C.uint64_t(len(data)))
	return errFromCode(Code(rc), b.d.lastError())
}

// Destroy освобождает буфер
func (b *Buffer) Destroy() {
	C.gpu_buffer_destroy(b.d.ptr, b.id)
}

// read читает size байт по смещению off в out
// out должен вмещать size байт
func (b *Buffer) Read(off uint64, out []byte) error {
	if len(out) == 0 {
		return nil
	}
	rc := C.gpu_buffer_read(b.d.ptr, b.id, C.uint64_t(off),
		C.uint64_t(len(out)), unsafe.Pointer(&out[0]), C.uint64_t(len(out)))
	return errFromCode(Code(rc), b.d.lastError())
}

// NewTexture создаёт 2D-текстуру. mips>1 включает мип-цепочку
func (d *Device) NewTexture(w, h uint32, format Format, mips int) (*Texture, error) {
	if mips < 1 {
		mips = 1
	}
	id := C.gpu_texture_create(d.ptr, C.uint32_t(w), C.uint32_t(h),
		C.int(format), C.int(mips))
	if id == 0 {
		return nil, errFromCode(CodeResource, d.lastError())
	}
	return &Texture{d: d, id: id, w: w, h: h}, nil
}

// Upload загружает пиксели и генерит мипы, если текстура с мипами
func (t *Texture) Upload(pixels []byte) error {
	if len(pixels) == 0 {
		return nil
	}
	rc := C.gpu_texture_upload(t.d.ptr, t.id,
		unsafe.Pointer(&pixels[0]), C.uint64_t(len(pixels)))
	return errFromCode(Code(rc), t.d.lastError())
}

// UploadMip загружает конкретный mip уровень
// используется когда mip уровни приходят готовыми (например из KTX2)
func (t *Texture) UploadMip(level int, pixels []byte) error {
	if len(pixels) == 0 {
		return nil
	}
	rc := C.gpu_texture_upload_mip(t.d.ptr, t.id, C.uint32_t(level),
		unsafe.Pointer(&pixels[0]), C.uint64_t(len(pixels)))
	return errFromCode(Code(rc), t.d.lastError())
}

// Destroy освобождает текстуру
func (t *Texture) Destroy() {
	C.gpu_texture_destroy(t.d.ptr, t.id)
}

// SamplerDesc параметры сэмплера
type SamplerDesc struct {
	Linear     bool
	Repeat     bool
	Mips       int
	Anisotropy uint32
	Compare    int
}

// NewSampler создаёт сэмплер
func (d *Device) NewSampler(desc SamplerDesc) (*Sampler, error) {
	id := C.gpu_sampler_create(d.ptr, b2i(desc.Linear), b2i(desc.Repeat),
		C.int(desc.Mips), C.uint32_t(desc.Anisotropy), C.int(desc.Compare))
	if id == 0 {
		return nil, errFromCode(CodeResource, d.lastError())
	}
	return &Sampler{d: d, id: id}, nil
}

// Destroy освобождает сэмплер
func (s *Sampler) Destroy() {
	C.gpu_sampler_destroy(s.d.ptr, s.id)
}

// NewShaderGLSL компилирует GLSL в SPIR-V через shaderc в рантайме
func (d *Device) NewShaderGLSL(stage Stage, src, name string) (*Shader, error) {
	csrc := C.CString(src)
	defer C.free(unsafe.Pointer(csrc))
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	id := C.gpu_shader_glsl(d.ptr, C.int(stage), csrc, cname)
	if id == 0 {
		return nil, errFromCode(CodeShader, d.lastError())
	}
	return &Shader{d: d, id: id}, nil
}

// NewShaderSPIRV создаёт модуль из готового SPIR-V
func (d *Device) NewShaderSPIRV(code []uint32) (*Shader, error) {
	if len(code) == 0 {
		return nil, errFromCode(CodeShader, "empty spirv")
	}
	id := C.gpu_shader_spirv(d.ptr,
		(*C.uint32_t)(unsafe.Pointer(&code[0])), C.uint64_t(len(code)))
	if id == 0 {
		return nil, errFromCode(CodeShader, d.lastError())
	}
	return &Shader{d: d, id: id}, nil
}

// Destroy освобождает шейдерный модуль
func (s *Shader) Destroy() {
	C.gpu_shader_destroy(s.d.ptr, s.id)
}

// VertexAttr описывает один вершинный атрибут
type VertexAttr struct {
	Location uint32
	Offset   uint32
	Format   AttrFormat
	Instance bool
}

// PipelineDesc описывает графический пайплайн
type PipelineDesc struct {
	Vertex         *Shader
	Fragment       *Shader
	Stride         uint32
	InstanceStride uint32
	Attrs          []VertexAttr
	Topology       Topology
	Cull           Cull
	DepthTest      bool
	DepthWrite     bool
	Blend          Blend
	PushSize       uint32
}

// NewPipeline создаёт графический пайплайн
func (d *Device) NewPipeline(desc PipelineDesc) (*Pipeline, error) {
	var attrs *C.struct_gpu_vertex_attr
	var cattrs []C.struct_gpu_vertex_attr
	if len(desc.Attrs) > 0 {
		cattrs = make([]C.struct_gpu_vertex_attr, len(desc.Attrs))
		for i, a := range desc.Attrs {
			cattrs[i] = C.struct_gpu_vertex_attr{
				location: C.uint32_t(a.Location),
				offset:   C.uint32_t(a.Offset),
				format:   C.int(a.Format),
				instance: C.uint32_t(b2i(a.Instance)),
			}
		}
		attrs = &cattrs[0]
	}

	var vs, fs C.gpu_shader
	if desc.Vertex != nil {
		vs = desc.Vertex.id
	}
	if desc.Fragment != nil {
		fs = desc.Fragment.id
	}

	cd := C.struct_gpu_pipeline_desc{
		vertex:          vs,
		fragment:        fs,
		stride:          C.uint32_t(desc.Stride),
		instance_stride: C.uint32_t(desc.InstanceStride),
		attrs:           attrs,
		attr_count:      C.uint32_t(len(desc.Attrs)),
		topology:        C.int(desc.Topology),
		cull:            C.int(desc.Cull),
		depth_test:      b2i(desc.DepthTest),
		depth_write:     b2i(desc.DepthWrite),
		blend:           C.int(desc.Blend),
		push_size:       C.uint32_t(desc.PushSize),
	}
	id := C.gpu_pipeline_create(d.ptr, cd)
	runtime.KeepAlive(cattrs)
	if id == 0 {
		return nil, errFromCode(CodePipeline, d.lastError())
	}
	return &Pipeline{d: d, id: id}, nil
}

// Destroy освобождает пайплайн
func (p *Pipeline) Destroy() {
	C.gpu_pipeline_destroy(p.d.ptr, p.id)
}

// newComputePipeline создаёт compute пайплайн
func (d *Device) NewComputePipeline(desc ComputePipeline) (*Pipeline, error) {
	var cs C.gpu_shader
	if desc.Shader != nil {
		cs = desc.Shader.id
	}
	id := C.gpu_compute_create(d.ptr, cs, C.uint32_t(desc.StorageBindings), C.uint32_t(desc.PushSize))
	if id == 0 {
		return nil, errFromCode(CodePipeline, d.lastError())
	}
	return &Pipeline{d: d, id: id}, nil
}

// RenderTarget offscreen цель рендера
type RenderTarget struct {
	d  *Device
	id C.gpu_render_target
	w  uint32
	h  uint32
}

// NewRenderTarget создаёт offscreen таргет
func (d *Device) NewRenderTarget(w, h uint32, format Format, depth bool) (*RenderTarget, error) {
	id := C.gpu_render_target_create(d.ptr, C.uint32_t(w), C.uint32_t(h),
		C.int(format), C.int(b2i(depth)))
	if id == 0 {
		return nil, errFromCode(CodeResource, d.lastError())
	}
	return &RenderTarget{d: d, id: id, w: w, h: h}, nil
}

// Destroy уничтожает таргет
func (t *RenderTarget) Destroy() {
	C.gpu_render_target_destroy(t.d.ptr, t.id)
}

// Width возвращает ширину таргета в пикселях
func (t *RenderTarget) Width() uint32 { return t.w }

// Height возвращает высоту таргета в пикселях
func (t *RenderTarget) Height() uint32 { return t.h }

// Color возвращает текстуру цветового вложения
func (t *RenderTarget) Color() *Texture {
	id := C.gpu_render_target_color(t.d.ptr, t.id)
	if id == 0 {
		return nil
	}
	return &Texture{d: t.d, id: id, w: t.w, h: t.h}
}

// NewDepthTarget создаёт depth only таргет
func (d *Device) NewDepthTarget(w, h uint32, format Format) (*RenderTarget, error) {
	id := C.gpu_depth_target_create(d.ptr, C.uint32_t(w), C.uint32_t(h), C.int(format))
	if id == 0 {
		return nil, errFromCode(CodeResource, d.lastError())
	}
	return &RenderTarget{d: d, id: id, w: w, h: h}, nil
}

// depth возвращает текстуру depth вложения
// семплируй после TextureBarrier в LayoutDepthStencilRead
func (t *RenderTarget) Depth() *Texture {
	id := C.gpu_render_target_depth(t.d.ptr, t.id)
	if id == 0 {
		return nil
	}
	return &Texture{d: t.d, id: id, w: t.w, h: t.h}
}
