// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример multi-pass: рендер сцены в offscreen-таргет, затем
// fullscreen post-process (тинт) в swapchain. Закрывает дыру offscreen
// render targets. Работает через gpu + graph

package main

import (
	"log"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
)

// шейдер для pass 1 (цветной треугольник в offscreen-таргет)
const sceneVert = `#version 450
layout(location = 0) in vec2 a_pos;
layout(location = 1) in vec3 a_col;
layout(location = 0) out vec3 v_col;
void main() {
	v_col = a_col;
	gl_Position = vec4(a_pos, 0.0, 1.0);
}
`

const sceneFrag = `#version 450
layout(location = 0) in vec3 v_col;
layout(location = 0) out vec4 out_color;
void main() {
	out_color = vec4(v_col, 1.0);
}
`

// пасс 2: fullscreen quad, семплирует таргет
const postVert = `#version 450
layout(location = 0) in vec2 a_pos;
layout(location = 0) out vec2 v_uv;
void main() {
	v_uv = a_pos * 0.5 + 0.5;
	gl_Position = vec4(a_pos, 0.0, 1.0);
}
`

const postFrag = `#version 450
layout(binding = 0) uniform sampler2D u_tex;
layout(location = 0) in vec2 v_uv;
layout(location = 0) out vec4 out_color;
void main() {
	vec3 c = texture(u_tex, v_uv).rgb;
	// простой тинт: усилим синий канал по краям
	float edge = distance(v_uv, vec2(0.5));
	c.b = mix(c.b, 1.0, edge * 0.8);
	out_color = vec4(c, 1.0);
}
`

func main() {
	dev, err := gpu.New(gpu.Config{Width: 800, Height: 800, Title: "vulcgo offscreen", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	// offscreen-таргет
	target, err := dev.NewRenderTarget(800, 800, gpu.FormatRGBA8Srgb, false)
	if err != nil {
		log.Fatalf("target: %v", err)
	}
	defer target.Destroy()

	// сцена: треугольник с цветами
	sceneVerts := gpu.PackF32([]float32{
		-0.7, -0.7, 1, 0, 0,
		0.7, -0.7, 0, 1, 0,
		0.0, 0.7, 0, 0, 1,
	})
	sceneVB, err := dev.NewBuffer(uint64(len(sceneVerts)), gpu.BufferVertex|gpu.BufferTransferDst, gpu.MemGPU)
	if err != nil {
		log.Fatalf("scene vb: %v", err)
	}
	defer sceneVB.Destroy()
	if err := sceneVB.Upload(0, sceneVerts); err != nil {
		log.Fatalf("upload: %v", err)
	}

	sceneVS, err := dev.NewShaderGLSL(gpu.StageVertex, sceneVert, "scene_vs")
	if err != nil {
		log.Fatalf("vs: %v", err)
	}
	defer sceneVS.Destroy()
	sceneFS, err := dev.NewShaderGLSL(gpu.StageFragment, sceneFrag, "scene_fs")
	if err != nil {
		log.Fatalf("fs: %v", err)
	}
	defer sceneFS.Destroy()
	scenePipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    sceneVS,
		Fragment:  sceneFS,
		Stride:    5 * 4,
		Topology:  gpu.TopologyTriangles,
		DepthTest: false,
		Attrs: []gpu.VertexAttr{
			{Location: 0, Offset: 0, Format: gpu.AttrVec2},
			{Location: 1, Offset: 2 * 4, Format: gpu.AttrVec3},
		},
	})
	if err != nil {
		log.Fatalf("scene pipe: %v", err)
	}
	defer scenePipe.Destroy()

	// post: fullscreen quad
	quadVerts := gpu.PackF32([]float32{
		-1, -1, 1, -1, -1, 1, 1, 1,
	})
	quadVB, err := dev.NewBuffer(uint64(len(quadVerts)), gpu.BufferVertex|gpu.BufferTransferDst, gpu.MemGPU)
	if err != nil {
		log.Fatalf("quad vb: %v", err)
	}
	defer quadVB.Destroy()
	if err := quadVB.Upload(0, quadVerts); err != nil {
		log.Fatalf("upload: %v", err)
	}

	postVS, err := dev.NewShaderGLSL(gpu.StageVertex, postVert, "post_vs")
	if err != nil {
		log.Fatalf("post vs: %v", err)
	}
	defer postVS.Destroy()
	postFS, err := dev.NewShaderGLSL(gpu.StageFragment, postFrag, "post_fs")
	if err != nil {
		log.Fatalf("post fs: %v", err)
	}
	defer postFS.Destroy()
	postPipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    postVS,
		Fragment:  postFS,
		Stride:    2 * 4,
		Topology:  gpu.TopologyTriangleStrip,
		DepthTest: false,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec2}},
	})
	if err != nil {
		log.Fatalf("post pipe: %v", err)
	}
	defer postPipe.Destroy()

	sampler, err := dev.NewSampler(gpu.SamplerDesc{Linear: true, Mips: 1})
	if err != nil {
		log.Fatalf("sampler: %v", err)
	}
	defer sampler.Destroy()

	dev.SetClear(0.05, 0.05, 0.07, 1.0)

	for !dev.ShouldClose() {
		dev.Poll()

		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}

		// пасс 1: сцена в offscreen-таргет
		g.PassRenderTarget(target, func(e *gpu.Encoder) {
			e.BindPipeline(scenePipe)
			e.BindVertex(sceneVB, 0, 0)
			e.Draw(3, 1, 0, 0)
		})
		// renderpass уже переводит color в layout для семплирования

		// пасс 2: пост-процесс в swapchain
		g.PassRender(func(e *gpu.Encoder) {
			e.BindPipeline(postPipe)
			e.BindVertex(quadVB, 0, 0)
			e.BindTexture(0, target.Color(), sampler)
			e.Draw(4, 1, 0, 0)
		})

		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
}
