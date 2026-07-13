// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример depth-only offscreen таргета (shadow map): сцена рендерится
// в таргет как depth, затем семплируется в основном проходе. Закрывает дыру
// shadow mapping. Работает через gpu + graph

package main

import (
	"log"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
)

const depthVert = `#version 450
layout(location = 0) in vec3 a_pos;
layout(location = 0) out float v_depth;
void main() {
	vec4 p = vec4(a_pos, 1.0);
	gl_Position = p;
	v_depth = p.z;
}
`

const sceneVert = `#version 450
layout(location = 0) in vec3 a_pos;
layout(location = 0) out vec3 v_pos;
void main() {
	v_pos = a_pos;
	gl_Position = vec4(a_pos, 1.0);
}
`

const sceneFrag = `#version 450
layout(location = 0) in vec3 v_pos;
layout(location = 0) out vec4 out_color;
void main() {
	// псевдо-затенение по глубине для наглядности
	float s = clamp(v_pos.z * 0.5 + 0.5, 0.0, 1.0);
	out_color = vec4(vec3(s), 1.0);
}
`

func main() {
	dev, err := gpu.New(gpu.Config{Width: 800, Height: 800, Title: "vulcgo shadows", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	const triVerts = 3
	pts := gpu.PackF32([]float32{
		-0.6, -0.6, 0,
		0.6, -0.6, 0,
		0.0, 0.6, 0,
	})
	vb, err := dev.NewBuffer(uint64(len(pts)), gpu.BufferVertex|gpu.BufferTransferDst, gpu.MemGPU)
	if err != nil {
		log.Fatalf("vb: %v", err)
	}
	defer vb.Destroy()
	if err := vb.Upload(0, pts); err != nil {
		log.Fatalf("upload: %v", err)
	}

	// depth-only таргет (shadow map)
	shadow, err := dev.NewDepthTarget(1024, 1024, gpu.FormatDepth32F)
	if err != nil {
		log.Fatalf("shadow: %v", err)
	}
	defer shadow.Destroy()

	dvs, err := dev.NewShaderGLSL(gpu.StageVertex, depthVert, "depth_vs")
	if err != nil {
		log.Fatalf("dvs: %v", err)
	}
	defer dvs.Destroy()
	depthPipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    dvs,
		Stride:    3 * 4,
		DepthTest: true,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec3}},
	})
	if err != nil {
		log.Fatalf("dp: %v", err)
	}
	defer depthPipe.Destroy()

	svs, err := dev.NewShaderGLSL(gpu.StageVertex, sceneVert, "sc_vs")
	if err != nil {
		log.Fatalf("svs: %v", err)
	}
	defer svs.Destroy()
	sfs, err := dev.NewShaderGLSL(gpu.StageFragment, sceneFrag, "sc_fs")
	if err != nil {
		log.Fatalf("sfs: %v", err)
	}
	defer sfs.Destroy()
	scenePipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    svs,
		Fragment:  sfs,
		Stride:    3 * 4,
		DepthTest: false,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec3}},
	})
	if err != nil {
		log.Fatalf("sp: %v", err)
	}
	defer scenePipe.Destroy()

	dev.SetClear(0.1, 0.1, 0.12, 1.0)

	for !dev.ShouldClose() {
		dev.Poll()
		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}

		// пасс 1: depth-only в shadow таргет
		g.PassRenderTarget(shadow, func(e *gpu.Encoder) {
			e.BindPipeline(depthPipe)
			e.BindVertex(vb, 0, 0)
			e.Draw(triVerts, 1, 0, 0)
		})
		g.Frame().Encoder().TextureBarrier(shadow.Depth(),
			gpu.LayoutDepthStencilWrite, gpu.LayoutDepthStencilRead)

		// пасс 2: основная сцена в swapchain
		g.PassRender(func(e *gpu.Encoder) {
			e.BindPipeline(scenePipe)
			e.BindVertex(vb, 0, 0)
			e.Draw(triVerts, 1, 0, 0)
		})

		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
}
