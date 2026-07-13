// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// encoder.go - запись командного потока кадра

package gpu

import "unsafe"

// опкоды, зеркалят enum из cmd.h
const (
	cmdBindPipeline   uint32 = 1
	cmdBindVertex     uint32 = 2
	cmdBindIndex      uint32 = 3
	cmdBindTexture    uint32 = 4
	cmdBindUniform    uint32 = 5
	cmdPushConst      uint32 = 6
	cmdSetViewport    uint32 = 7
	cmdSetScissor     uint32 = 8
	cmdDraw           uint32 = 9
	cmdDrawIndexed    uint32 = 10
	cmdDispatch       uint32 = 11
	cmdBindStorage    uint32 = 12
	cmdBeginCompute   uint32 = 13
	cmdBeginPass      uint32 = 14
	cmdEndPass        uint32 = 15
	cmdTextureBarrier uint32 = 16
	cmdBufferBarrier  uint32 = 17
	cmdBindJoints     uint32 = 18
)

// раскладка команд совпадает с cmd.h
type rawBindPipeline struct {
	op, pipeline uint32
}

type rawBindVertex struct {
	op, buffer uint32
	slot, pad  uint32
	offset     uint64
}

type rawBindIndex struct {
	op, buffer uint32
	offset     uint64
	wide, pad  uint32
}

type rawBindTexture struct {
	op, binding, texture, sampler uint32
}

type rawBindUniform struct {
	op, binding, buffer, pad uint32
	offset, size             uint64
}

type rawPush struct {
	op, offset, size, dataOff uint32
}

type rawViewport struct {
	op                             uint32
	x, y, w, h, minDepth, maxDepth float32
}

type rawScissor struct {
	op   uint32
	x, y int32
	w, h uint32
}

type rawDraw struct {
	op, vertexCount, instanceCount, firstVertex, firstInstance uint32
}

type rawDrawIndexed struct {
	op, indexCount, instanceCount, firstIndex uint32
	vertexOffset                              int32
	firstInstance                             uint32
}

type rawDispatch struct {
	op, groupsX, groupsY, groupsZ uint32
}

type rawBindStorage struct {
	op, binding, buffer, pad uint32
	offset, size             uint64
}

type rawBindJoints struct {
	op, buffer, pad0, pad1 uint32
}

type rawBeginCompute struct {
	op uint32
}

type rawPass struct {
	op     uint32
	target uint32
}

// TextureLayout - целевой layout для TextureBarrier
type TextureLayout uint32

const (
	LayoutUndefined         TextureLayout = 0
	LayoutTransferDst       TextureLayout = 1
	LayoutShaderRead        TextureLayout = 2
	LayoutColorAttachment   TextureLayout = 3
	LayoutDepthStencilWrite TextureLayout = 4
	LayoutDepthStencilRead  TextureLayout = 5
)

type rawTextureBarrier struct {
	op, texture, from, to uint32
}

type rawBufferBarrier struct {
	op, buffer, srcAccess, dstAccess uint32
}

// Encoder накапливает команды кадра. не потокобезопасен
type Encoder struct {
	d    *Device
	cmd  []byte
	data []byte
}

func newEncoder(d *Device) *Encoder {
	return &Encoder{
		d:    d,
		cmd:  make([]byte, 0, 64*1024),
		data: make([]byte, 0, 16*1024),
	}
}

func (e *Encoder) reset() {
	e.cmd = e.cmd[:0]
	e.data = e.data[:0]
}

// put копирует произвольную команду в поток
func put[T any](e *Encoder, c T) {
	n := int(unsafe.Sizeof(c))
	src := unsafe.Slice((*byte)(unsafe.Pointer(&c)), n)
	e.cmd = append(e.cmd, src...)
}

// BindPipeline привязывает пайплайн для последующих draw
func (e *Encoder) BindPipeline(p *Pipeline) {
	put(e, rawBindPipeline{op: cmdBindPipeline, pipeline: uint32(p.id)})
}

// BindVertex привязывает вершинный буфер. slot 0 = per-vertex, 1 = per-instance
func (e *Encoder) BindVertex(b *Buffer, offset uint64, slot uint32) {
	put(e, rawBindVertex{op: cmdBindVertex, buffer: uint32(b.id), slot: slot, offset: offset})
}

// BindIndex привязывает индексный буфер. wide=true для uint32 индексов
func (e *Encoder) BindIndex(b *Buffer, offset uint64, wide bool) {
	var w uint32
	if wide {
		w = 1
	}
	put(e, rawBindIndex{op: cmdBindIndex, buffer: uint32(b.id), offset: offset, wide: w})
}

// BindTexture привязывает текстуру и сэмплер к слоту binding (0..7)
func (e *Encoder) BindTexture(binding uint32, t *Texture, s *Sampler) {
	put(e, rawBindTexture{
		op:      cmdBindTexture,
		binding: binding,
		texture: uint32(t.id),
		sampler: uint32(s.id),
	})
}

// BindUniform привязывает диапазон буфера к uniform-слоту (binding 0)
func (e *Encoder) BindUniform(b *Buffer, offset, size uint64) {
	put(e, rawBindUniform{op: cmdBindUniform, buffer: uint32(b.id), offset: offset, size: size})
}

// PushConstants записывает push-константы. Данные копируются в blob кадра
func (e *Encoder) PushConstants(offset uint32, data []byte) {
	dataOff := uint32(len(e.data))
	e.data = append(e.data, data...)
	put(e, rawPush{op: cmdPushConst, offset: offset, size: uint32(len(data)), dataOff: dataOff})
}

// SetViewport задаёт viewport
func (e *Encoder) SetViewport(x, y, w, h, minDepth, maxDepth float32) {
	put(e, rawViewport{op: cmdSetViewport, x: x, y: y, w: w, h: h, minDepth: minDepth, maxDepth: maxDepth})
}

// SetScissor задаёт прямоугольник отсечения
func (e *Encoder) SetScissor(x, y int32, w, h uint32) {
	put(e, rawScissor{op: cmdSetScissor, x: x, y: y, w: w, h: h})
}

// Draw рисует непроиндексированные вершины
func (e *Encoder) Draw(vertexCount, instanceCount, firstVertex, firstInstance uint32) {
	put(e, rawDraw{
		op:            cmdDraw,
		vertexCount:   vertexCount,
		instanceCount: instanceCount,
		firstVertex:   firstVertex,
		firstInstance: firstInstance,
	})
}

// DrawIndexed рисует по индексному буферу
func (e *Encoder) DrawIndexed(indexCount, instanceCount, firstIndex uint32, vertexOffset int32, firstInstance uint32) {
	put(e, rawDrawIndexed{
		op:            cmdDrawIndexed,
		indexCount:    indexCount,
		instanceCount: instanceCount,
		firstIndex:    firstIndex,
		vertexOffset:  vertexOffset,
		firstInstance: firstInstance,
	})
}

// BeginCompute закрывает render pass (если открыт) и переключает в compute-режим
func (e *Encoder) BeginCompute() {
	put(e, rawBeginCompute{op: cmdBeginCompute})
}

// BindStorage привязывает storage-буфер к слоту binding compute-пайплайна
func (e *Encoder) BindStorage(binding uint32, b *Buffer, offset, size uint64) {
	put(e, rawBindStorage{op: cmdBindStorage, binding: binding, buffer: uint32(b.id), offset: offset, size: size})
}

// Dispatch запускает compute-шейдер с указанным числом групп
func (e *Encoder) Dispatch(groupsX, groupsY, groupsZ uint32) {
	put(e, rawDispatch{op: cmdDispatch, groupsX: groupsX, groupsY: groupsY, groupsZ: groupsZ})
}

// bindJoints привязывает storage-буфер суставов (skinning) к binding 9 графического
// набора дескрипторов. Должен вызываться перед draw skinned-меsh-а
func (e *Encoder) BindJoints(b *Buffer) {
	put(e, rawBindJoints{op: cmdBindJoints, buffer: uint32(b.id)})
}

// beginPass открывает render pass в swapchain (явное управление для
// мульти-пасса и compute между пассами). Игнорируется, если pass уже открыт
func (e *Encoder) BeginPass() {
	put(e, rawPass{op: cmdBeginPass})
}

// beginTargetPass открывает render pass в offscreen-таргете t. Игнорируется,
// если pass уже открыт
func (e *Encoder) BeginTargetPass(t *RenderTarget) {
	put(e, rawPass{op: cmdBeginPass, target: uint32(t.id)})
}

// EndPass закрывает render pass. Игнорируется, если pass не открыт
func (e *Encoder) EndPass() {
	put(e, rawPass{op: cmdEndPass})
}

// textureBarrier переводит текстуру между layout-ами с барьером. Нужен
// между пассами (например offscreen render -> sampled)
func (e *Encoder) TextureBarrier(t *Texture, from, to TextureLayout) {
	put(e, rawTextureBarrier{op: cmdTextureBarrier, texture: uint32(t.id), from: uint32(from), to: uint32(to)})
}

// bufferBarrier переводит буфер между стадиями доступа. Типичный сценарий:
// compute пишет storage-буфер, затем графика читает его как vertex/uniform
// src и dst: комбинация флагов AccessStorage/AccessVertex/AccessUniform
func (e *Encoder) BufferBarrier(b *Buffer, src, dst BufferAccess) {
	put(e, rawBufferBarrier{op: cmdBufferBarrier, buffer: uint32(b.id),
		srcAccess: uint32(src), dstAccess: uint32(dst)})
}
