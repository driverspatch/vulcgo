// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример compute: шейдер пишет позиции точек в storage-буфер,
// затем graphics рисует их как точки. Показывает compute + graphics
// в одном кадре через общее ядро

package main

import (
	"log"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
)

const computeGLSL = `#version 450
layout(binding = 0) buffer Pos {
	vec2 p[];
};
layout(binding = 1) uniform Params {
	float u_time;
	float u_count;
};
void main() {
	uint i = gl_GlobalInvocationID.x;
	if (i >= uint(u_count)) return;
	float a = float(i) / u_count * 6.2831853 + u_time;
	p[i] = vec2(cos(a), sin(a)) * 0.6;
}
`

const vertGLSL = `#version 450
layout(location = 0) in vec2 a_pos;
void main() {
	gl_Position = vec4(a_pos, 0.0, 1.0);
	gl_PointSize = 4.0;
}
`

const fragGLSL = `#version 450
layout(location = 0) out vec4 out_color;
void main() {
	out_color = vec4(0.4, 0.9, 1.0, 1.0);
}
`

func main() {
	dev, err := gpu.New(gpu.Config{Width: 800, Height: 800, Title: "vulcgo compute", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	count := uint32(1024)
	posBytes := int(count) * 8 // vec2

	// буфер одновременно storage (для compute) и vertex (для graphics)
	// device local для надёжности после compute write -> vertex read
	pos, err := dev.NewBuffer(uint64(posBytes),
		gpu.BufferStorage|gpu.BufferVertex|gpu.BufferTransferDst, gpu.MemGPU)
	if err != nil {
		log.Fatalf("pos: %v", err)
	}
	defer pos.Destroy()

	// uniform с t и count (CPU пишет, compute читает)
	params, err := dev.NewBuffer(8, gpu.BufferUniform|gpu.BufferTransferDst, gpu.MemCPUToGPU)
	if err != nil {
		log.Fatalf("params: %v", err)
	}
	defer params.Destroy()

	cs, err := dev.NewShaderGLSL(gpu.StageCompute, computeGLSL, "cs")
	if err != nil {
		log.Fatalf("cs: %v", err)
	}
	defer cs.Destroy()
	pipe, err := dev.NewComputePipeline(gpu.ComputePipeline{Shader: cs, StorageBindings: 1, PushSize: 0})
	if err != nil {
		log.Fatalf("compute pipe: %v", err)
	}
	defer pipe.Destroy()

	vs, err := dev.NewShaderGLSL(gpu.StageVertex, vertGLSL, "vs")
	if err != nil {
		log.Fatalf("vs: %v", err)
	}
	defer vs.Destroy()
	fs, err := dev.NewShaderGLSL(gpu.StageFragment, fragGLSL, "fs")
	if err != nil {
		log.Fatalf("fs: %v", err)
	}
	defer fs.Destroy()
	gpipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    vs,
		Fragment:  fs,
		Topology:  gpu.TopologyPoints,
		DepthTest: false,
		Stride:    8,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec2}},
	})
	if err != nil {
		log.Fatalf("gpipe: %v", err)
	}
	defer gpipe.Destroy()

	dev.SetClear(0.05, 0.05, 0.07, 1.0)

	for !dev.ShouldClose() {
		dev.Poll()
		t := float32(dev.Time())
		if err := params.Upload(0, gpu.PackF32([]float32{t, float32(count)})); err != nil {
			log.Fatalf("upload: %v", err)
		}

		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}

		// compute: записать позиции точек в storage-буфер
		g.PassCompute(func(e *gpu.Encoder) {
			e.BindPipeline(pipe)
			e.BindStorage(0, pos, 0, uint64(posBytes))
			e.BindUniform(params, 0, 8)
			e.Dispatch((count+255)/256, 1, 1)
			// явный барьер: storage-запись compute -> чтение как vertex-буфера
			e.BufferBarrier(pos, gpu.AccessStorage, gpu.AccessVertex)
		})

		// graphics: нарисовать точки
		g.PassRender(func(e *gpu.Encoder) {
			e.BindPipeline(gpipe)
			e.BindVertex(pos, 0, 0)
			e.Draw(count, 1, 0, 0)
		})

		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
}
