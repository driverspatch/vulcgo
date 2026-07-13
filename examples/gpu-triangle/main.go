// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - минимальный пример: треугольник с вершинными цветами
// Показывает реальное использование gpu/: ресурсы, пайплайн, кадр

package main

import (
	"fmt"
	"log"

	"github.com/org-fe/vulcgo/gpu"
)

const vertGLSL = `#version 450
layout(location = 0) in vec2 a_pos;
layout(location = 1) in vec3 a_color;
layout(location = 0) out vec3 v_color;
void main() {
	v_color = a_color;
	gl_Position = vec4(a_pos, 0.0, 1.0);
}
`

const fragGLSL = `#version 450
layout(location = 0) in vec3 v_color;
layout(location = 0) out vec4 out_color;
void main() {
	out_color = vec4(v_color, 1.0);
}
`

func main() {
	dev, err := gpu.New(gpu.Config{
		Width:  800,
		Height: 600,
		Title:  "vulcgo triangle",
		VSync:  true,
		MSAA:   1,
	})
	if err != nil {
		log.Fatalf("gpu.New: %v", err)
	}
	defer dev.Close()

	// вершины: position(2f) + color(3f) = 5 float, stride 20
	verts := []float32{
		0.0, 0.8, 1.0, 0.2, 0.2,
		-0.8, -0.8, 0.2, 1.0, 0.2,
		0.8, -0.8, 0.2, 0.2, 1.0,
	}
	vb, err := dev.NewBuffer(uint64(len(verts)*4), gpu.BufferVertex, gpu.MemGPUToCPU)
	if err != nil {
		log.Fatalf("vb: %v", err)
	}
	defer vb.Destroy()
	if err := vb.Upload(0, gpu.PackF32(verts)); err != nil {
		log.Fatalf("upload: %v", err)
	}

	vs, err := dev.NewShaderGLSL(gpu.StageVertex, vertGLSL, "vert")
	if err != nil {
		log.Fatalf("vs: %v", err)
	}
	defer vs.Destroy()
	fs, err := dev.NewShaderGLSL(gpu.StageFragment, fragGLSL, "frag")
	if err != nil {
		log.Fatalf("fs: %v", err)
	}
	defer fs.Destroy()

	pipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    vs,
		Fragment:  fs,
		Stride:    20,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec2}, {Location: 1, Offset: 8, Format: gpu.AttrVec3}},
		Cull:      gpu.CullNone,
		DepthTest: false,
	})
	if err != nil {
		log.Fatalf("pipe: %v", err)
	}
	defer pipe.Destroy()

	dev.SetClear(0.05, 0.05, 0.07, 1.0)

	for !dev.ShouldClose() {
		dev.Poll()
		f, err := dev.Begin()
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		e := f.Encoder()
		e.BindPipeline(pipe)
		e.BindVertex(vb, 0, 0)
		e.Draw(3, 1, 0, 0)
		if err := f.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}

	fmt.Println("done")
}
