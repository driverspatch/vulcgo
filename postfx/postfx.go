// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// postfx.go - пост-обработка: HDR bloom + tone mapping. Сцена рендерится
// вызывающим (render3d) в HDR offscreen target (RGBA16F), затем пост-пайплайн
// делает bright-pass, размытие по Гауссу и финальный composite с tone mapping
// (ACES) в swapchain

package postfx

import (
	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/verr"
)

const brightGLSL = `#version 450
layout(location = 0) out vec2 v_uv;
void main() {
	vec2 uv[3] = vec2[](vec2(0.0, 0.0), vec2(2.0, 0.0), vec2(0.0, 2.0));
	v_uv = uv[gl_VertexIndex];
	gl_Position = vec4(uv[gl_VertexIndex] * 2.0 - 1.0, 0.0, 1.0);
}
`

const brightFrag = `#version 450
layout(location = 0) in vec2 v_uv;
layout(location = 0) out vec4 out_color;
layout(binding = 1) uniform sampler2D u_src;
void main() {
	vec3 c = texture(u_src, v_uv).rgb;
	float l = dot(c, vec3(0.2126, 0.7152, 0.0722));
	float k = max(l - 1.0, 0.0) / max(l, 1e-4);
	out_color = vec4(c * k, 1.0);
}
`

const blurFrag = `#version 450
layout(location = 0) in vec2 v_uv;
layout(location = 0) out vec4 out_color;
layout(binding = 1) uniform sampler2D u_src;
layout(push_constant) uniform PC { vec2 u_dir; } pc;
void main() {
	vec3 sum = vec3(0.0);
	float w[5] = float[](0.227, 0.194, 0.121, 0.054, 0.016);
	sum += texture(u_src, v_uv).rgb * w[0];
	for (int i = 1; i < 5; i++) {
		vec2 o = pc.u_dir * float(i) * 1.0;
		sum += texture(u_src, v_uv + o).rgb * w[i];
		sum += texture(u_src, v_uv - o).rgb * w[i];
	}
	out_color = vec4(sum, 1.0);
}
`

const compositeFrag = `#version 450
layout(location = 0) in vec2 v_uv;
layout(location = 0) out vec4 out_color;
layout(binding = 1) uniform sampler2D u_scene;
layout(binding = 2) uniform sampler2D u_bloom;
void main() {
	vec3 s = texture(u_scene, v_uv).rgb;
	vec3 b = texture(u_bloom, v_uv).rgb;
	vec3 c = s + b * 0.6;
	// aCES filmic tone mapping
	c *= 1.0;
	c = (c*(2.51*c+0.03))/(c*(2.43*c+0.59)+0.14);
	out_color = vec4(clamp(c, 0.0, 1.0), 1.0);
}
`

// Effect - пост-обработка HDR сцены
type Effect struct {
	dev        *gpu.Device
	hdr        *gpu.RenderTarget
	bright     *gpu.RenderTarget
	blurTmp    *gpu.RenderTarget
	vs         *gpu.Shader
	brightFs   *gpu.Shader
	blurFs     *gpu.Shader
	compFs     *gpu.Shader
	brightPipe *gpu.Pipeline
	blurPipe   *gpu.Pipeline
	compPipe   *gpu.Pipeline
	sampler    *gpu.Sampler
}

// New создаёт эффект под размер кадра w x h. HDR target в RGBA16F
func New(dev *gpu.Device, w, h uint32) (*Effect, error) {
	e := &Effect{dev: dev}
	hdr, err := dev.NewRenderTarget(w, h, gpu.FormatRGBA16F, true)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "fx hdr target", err)
	}
	e.hdr = hdr
	hw, hh := w/2, h/2
	if hw < 1 {
		hw = 1
	}
	if hh < 1 {
		hh = 1
	}
	bright, err := dev.NewRenderTarget(hw, hh, gpu.FormatRGBA16F, false)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "fx bright target", err)
	}
	e.bright = bright
	blurTmp, err := dev.NewRenderTarget(hw, hh, gpu.FormatRGBA16F, false)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "fx blur target", err)
	}
	e.blurTmp = blurTmp

	vs, err := dev.NewShaderGLSL(gpu.StageVertex, brightGLSL, "fx_vs")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "fx vertex", err)
	}
	e.vs = vs
	bfs, err := dev.NewShaderGLSL(gpu.StageFragment, brightFrag, "fx_bright")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "fx bright", err)
	}
	e.brightFs = bfs
	uf, err := dev.NewShaderGLSL(gpu.StageFragment, blurFrag, "fx_blur")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "fx blur", err)
	}
	e.blurFs = uf
	cf, err := dev.NewShaderGLSL(gpu.StageFragment, compositeFrag, "fx_comp")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "fx composite", err)
	}
	e.compFs = cf

	smp, err := dev.NewSampler(gpu.SamplerDesc{Linear: true, Mips: 1})
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "fx sampler", err)
	}
	e.sampler = smp

	mk := func(fs *gpu.Shader, push int) (*gpu.Pipeline, error) {
		p, err := dev.NewPipeline(gpu.PipelineDesc{
			Vertex:   vs,
			Fragment: fs,
			Blend:    gpu.BlendNone,
			PushSize: uint32(push),
		})
		if err != nil {
			return nil, verr.Wrap(verr.CodePipeline, "fx pipeline", err)
		}
		return p, nil
	}
	if e.brightPipe, err = mk(bfs, 0); err != nil {
		return nil, err
	}
	if e.blurPipe, err = mk(uf, 8); err != nil {
		return nil, err
	}
	if e.compPipe, err = mk(cf, 0); err != nil {
		return nil, err
	}
	return e, nil
}

// Close освобождает ресурсы
func (e *Effect) Close() {
	if e.compPipe != nil {
		e.compPipe.Destroy()
	}
	if e.blurPipe != nil {
		e.blurPipe.Destroy()
	}
	if e.brightPipe != nil {
		e.brightPipe.Destroy()
	}
	if e.sampler != nil {
		e.sampler.Destroy()
	}
	if e.compFs != nil {
		e.compFs.Destroy()
	}
	if e.blurFs != nil {
		e.blurFs.Destroy()
	}
	if e.brightFs != nil {
		e.brightFs.Destroy()
	}
	if e.vs != nil {
		e.vs.Destroy()
	}
	if e.blurTmp != nil {
		e.blurTmp.Destroy()
	}
	if e.bright != nil {
		e.bright.Destroy()
	}
	if e.hdr != nil {
		e.hdr.Destroy()
	}
}

// HDR возвращает HDR-таргет, в который нужно рендерить сцену
func (e *Effect) HDR() *gpu.RenderTarget { return e.hdr }

// apply прогоняет пост-конвейер и выводит результат в swapchain через graph g
// HDR target должен быть уже заполнен вызывающим (render3d.DrawToTarget)
func (e *Effect) Apply(g *graph.Graph) error {
	// hdr готов, переводим в sampled
	g.Frame().Encoder().TextureBarrier(e.hdr.Color(),
		gpu.LayoutColorAttachment, gpu.LayoutShaderRead)

	// bright-pass в half-res
	g.PassRenderTarget(e.bright, func(te *gpu.Encoder) {
		te.BindPipeline(e.brightPipe)
		te.BindTexture(0, e.hdr.Color(), e.sampler)
		e.fullscreen(te)
	})
	g.Frame().Encoder().TextureBarrier(e.bright.Color(),
		gpu.LayoutColorAttachment, gpu.LayoutShaderRead)

	// размываем по горизонтали и вертикали
	g.PassRenderTarget(e.blurTmp, func(te *gpu.Encoder) {
		te.BindPipeline(e.blurPipe)
		te.BindTexture(0, e.bright.Color(), e.sampler)
		dir := []float32{1.0 / float32(e.bright.Width()), 0}
		te.PushConstants(0, gpu.PackF32(dir))
		e.fullscreen(te)
	})
	g.Frame().Encoder().TextureBarrier(e.blurTmp.Color(),
		gpu.LayoutColorAttachment, gpu.LayoutShaderRead)
	g.PassRenderTarget(e.bright, func(te *gpu.Encoder) {
		te.BindPipeline(e.blurPipe)
		te.BindTexture(0, e.blurTmp.Color(), e.sampler)
		dir := []float32{0, 1.0 / float32(e.bright.Height())}
		te.PushConstants(0, gpu.PackF32(dir))
		e.fullscreen(te)
	})
	g.Frame().Encoder().TextureBarrier(e.bright.Color(),
		gpu.LayoutColorAttachment, gpu.LayoutShaderRead)

	// composite + tonemap в swapchain
	g.PassRender(func(te *gpu.Encoder) {
		te.BindPipeline(e.compPipe)
		te.BindTexture(0, e.hdr.Color(), e.sampler)
		te.BindTexture(1, e.bright.Color(), e.sampler)
		e.fullscreen(te)
	})
	return nil
}

func (e *Effect) fullscreen(te *gpu.Encoder) {
	// fullscreen triangle через 3 вершины (a_uv в [-1..1] через vert шейдер)
	te.Draw(3, 1, 0, 0)
}
