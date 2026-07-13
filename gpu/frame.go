// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// frame.go - жизненный цикл кадра

package gpu

/*
#include "core.h"
*/
import "C"

import "unsafe"

// Frame активный кадр
type Frame struct {
	d   *Device
	enc *Encoder
	end bool
}

// Begin готовит swapchain и открывает кадр
func (d *Device) Begin() (*Frame, error) {
	return d.BeginEx(true)
}

// BeginEx оставляет управление pass вызывающему
func (d *Device) BeginEx(autoPass bool) (*Frame, error) {
	rc := C.gpu_begin_frame_ex(d.ptr, b2i(autoPass))
	if Code(rc) != CodeOK {
		return nil, errFromCode(Code(rc), d.lastError())
	}
	d.enc.reset()
	return &Frame{d: d, enc: d.enc}, nil
}

// Encoder возвращает энкодер кадра
func (f *Frame) Encoder() *Encoder {
	return f.enc
}

// End отправляет команды и показывает кадр
func (f *Frame) End() error {
	if f.end {
		return nil
	}
	f.end = true
	e := f.enc

	var cmdPtr, dataPtr unsafe.Pointer
	if len(e.cmd) > 0 {
		cmdPtr = unsafe.Pointer(&e.cmd[0])
	}
	if len(e.data) > 0 {
		dataPtr = unsafe.Pointer(&e.data[0])
	}

	rc := C.gpu_submit(f.d.ptr, cmdPtr, C.uint64_t(len(e.cmd)),
		dataPtr, C.uint64_t(len(e.data)))
	if Code(rc) != CodeOK {
		return errFromCode(Code(rc), f.d.lastError())
	}

	rc = C.gpu_end_frame(f.d.ptr)
	if Code(rc) != CodeOK {
		return errFromCode(Code(rc), f.d.lastError())
	}
	return nil
}
