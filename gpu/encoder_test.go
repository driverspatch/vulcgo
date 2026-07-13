// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// encoder_test.go - проверяет бинарный контракт командного потока

package gpu

import (
	"encoding/binary"
	"math"
	"testing"
	"unsafe"
)

func TestDepthLayoutValues(t *testing.T) {
	// from и to должны совпадать с cmd.h
	if LayoutDepthStencilWrite != 4 || LayoutDepthStencilRead != 5 {
		t.Errorf("depth layout constants changed: write=%d read=%d", LayoutDepthStencilWrite, LayoutDepthStencilRead)
	}
	if LayoutColorAttachment != 3 || LayoutShaderRead != 2 {
		t.Errorf("color layout constants changed")
	}
}

func TestBlendValues(t *testing.T) {
	if BlendNone != 0 || BlendAlpha != 1 || BlendAdd != 2 || BlendPremul != 3 {
		t.Errorf("blend constants mismatch")
	}
}

func TestRawStructSizes(t *testing.T) {
	cases := []struct {
		name string
		sz   uintptr
		want uintptr
	}{
		{"bind_pipeline", unsafe.Sizeof(rawBindPipeline{}), 8},
		{"bind_vertex", unsafe.Sizeof(rawBindVertex{}), 24},
		{"bind_index", unsafe.Sizeof(rawBindIndex{}), 24},
		{"bind_texture", unsafe.Sizeof(rawBindTexture{}), 16},
		{"bind_uniform", unsafe.Sizeof(rawBindUniform{}), 32},
		{"push", unsafe.Sizeof(rawPush{}), 16},
		{"viewport", unsafe.Sizeof(rawViewport{}), 28},
		{"scissor", unsafe.Sizeof(rawScissor{}), 20},
		{"draw", unsafe.Sizeof(rawDraw{}), 20},
		{"draw_indexed", unsafe.Sizeof(rawDrawIndexed{}), 24},
		{"dispatch", unsafe.Sizeof(rawDispatch{}), 16},
		{"bind_storage", unsafe.Sizeof(rawBindStorage{}), 32},
		{"begin_compute", unsafe.Sizeof(rawBeginCompute{}), 4},
		{"begin_pass", unsafe.Sizeof(rawPass{}), 8},
		{"texture_barrier", unsafe.Sizeof(rawTextureBarrier{}), 16},
		{"buffer_barrier", unsafe.Sizeof(rawBufferBarrier{}), 16},
	}
	for _, c := range cases {
		if c.sz != c.want {
			t.Errorf("%s size = %d, want %d", c.name, c.sz, c.want)
		}
	}
}

func TestBeginTargetPassEncodesTarget(t *testing.T) {
	e := newEncoder(nil)
	// target id 7 лежит после op
	e.BeginTargetPass(&RenderTarget{id: 7})
	if len(e.cmd) != 8 {
		t.Fatalf("cmd len = %d, want 8", len(e.cmd))
	}
	op := binary.LittleEndian.Uint32(e.cmd[0:4])
	target := binary.LittleEndian.Uint32(e.cmd[4:8])
	if op != cmdBeginPass {
		t.Errorf("op = %d, want %d", op, cmdBeginPass)
	}
	if target != 7 {
		t.Errorf("target = %d, want 7", target)
	}
}

func TestBufferBarrierEncodesAccess(t *testing.T) {
	e := newEncoder(nil)
	e.BufferBarrier(&Buffer{id: 5}, AccessStorage, AccessVertex)
	if len(e.cmd) != 16 {
		t.Fatalf("cmd len = %d, want 16", len(e.cmd))
	}
	buf := e.cmd
	if binary.LittleEndian.Uint32(buf[0:4]) != cmdBufferBarrier {
		t.Errorf("op wrong")
	}
	if binary.LittleEndian.Uint32(buf[4:8]) != 5 {
		t.Errorf("buffer = %d, want 5", binary.LittleEndian.Uint32(buf[4:8]))
	}
	if binary.LittleEndian.Uint32(buf[8:12]) != 1 {
		t.Errorf("srcAccess = %d, want 1", binary.LittleEndian.Uint32(buf[8:12]))
	}
	if binary.LittleEndian.Uint32(buf[12:16]) != 2 {
		t.Errorf("dstAccess = %d, want 2", binary.LittleEndian.Uint32(buf[12:16]))
	}
}

func TestPackF32Roundtrip(t *testing.T) {
	src := []float32{0, 1, -2.5, 3.14159}
	b := PackF32(src)
	if len(b) != len(src)*4 {
		t.Fatalf("len = %d, want %d", len(b), len(src)*4)
	}
	for i, f := range src {
		got := math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
		if got != f {
			t.Errorf("[%d] = %v, want %v", i, got, f)
		}
	}
}
