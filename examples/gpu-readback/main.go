// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример чтения GPU-буфера обратно в CPU (readback). Создаём
// storage-буфер, пишем через compute, читаем результат. Показывает Buffer.Read

package main

import (
	"encoding/binary"
	"fmt"
	"log"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
)

func u32(b []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}

const csGLSL = `#version 450
layout(local_size_x = 256) in;
layout(binding = 0) buffer Data {
	uint a[];
};
layout(binding = 1) uniform Dummy { uint pad; };
void main() {
	uint i = gl_GlobalInvocationID.x;
	if (i >= 1024u) return;
	a[i] = i * 2;
}
`

func main() {
	dev, err := gpu.New(gpu.Config{Width: 400, Height: 300, Title: "vulcgo readback", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	n := uint32(1024)
	bufBytes := int(n) * 4
	buf, err := dev.NewBuffer(uint64(bufBytes),
		gpu.BufferStorage|gpu.BufferTransferDst|gpu.BufferTransferSrc, gpu.MemGPUToCPU)
	if err != nil {
		log.Fatalf("buf: %v", err)
	}
	defer buf.Destroy()

	cs, err := dev.NewShaderGLSL(gpu.StageCompute, csGLSL, "cs")
	if err != nil {
		log.Fatalf("cs: %v", err)
	}
	defer cs.Destroy()
	pipe, err := dev.NewComputePipeline(gpu.ComputePipeline{Shader: cs, StorageBindings: 1})
	if err != nil {
		log.Fatalf("pipe: %v", err)
	}
	defer pipe.Destroy()

	// однократный dispatch (вне кадра-презента, но через graph для единообразия)
	g, err := graph.New(dev)
	if err != nil {
		log.Fatalf("begin: %v", err)
	}
	g.PassCompute(func(e *gpu.Encoder) {
		e.BindPipeline(pipe)
		e.BindStorage(0, buf, 0, uint64(bufBytes))
		e.Dispatch((n+255)/256, 1, 1)
		// no barrier needed; subsequent gpu_buffer_read submit on same queue will see results
	})
	if err := g.End(); err != nil {
		log.Fatalf("end: %v", err)
	}

	out := make([]byte, bufBytes)
	if err := buf.Read(0, out); err != nil {
		log.Fatalf("read: %v", err)
	}
	// проверим первые/последние значения
	fmt.Printf("readback[%d]=%d readback[%d]=%d\n", 0, u32(out, 0), n-1, u32(out, bufBytes-4))
}
