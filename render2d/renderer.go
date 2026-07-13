// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// 2d batch renderer. рисует спрайты одним draw с инстансингом
// данные инстансов пишутся в streaming буфер и заливаются одним upload перед командами

package render2d

import (
	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/verr"
	"github.com/org-fe/vulcgo/vmath"
)

const maxInstances = 1 << 16

const vertGLSL = `#version 450
layout(location = 0) in vec2 a_pos;      // локальные координаты квада [0,1]
layout(location = 1) in vec2 i_off;      // смещение спрайта
layout(location = 2) in vec2 i_size;     // размер спрайта
layout(location = 3) in vec4 i_color;    // цвет
layout(location = 4) in vec4 i_uv;       // uv-прямоугольник текстуры
layout(location = 0) out vec2 v_uv;
layout(location = 1) out vec4 v_color;
layout(push_constant) uniform PC {
	mat4 u_proj;
} pc;
void main() {
	v_uv = mix(i_uv.xy, i_uv.zw, a_pos);
	vec2 world = i_off + a_pos * i_size;
	v_color = i_color;
	gl_Position = pc.u_proj * vec4(world, 0.0, 1.0);
}
`

const fragGLSL = `#version 450
layout(location = 0) in vec2 v_uv;
layout(location = 1) in vec4 v_color;
layout(location = 0) out vec4 out_color;
layout(binding = 1) uniform sampler2D u_tex;
void main() {
	vec4 t = texture(u_tex, v_uv);
	out_color = t * v_color;
}
`

// instanceFloats один спрайт 12 float: offset2 + size2 + color4 + uv4
const instanceFloats = 12
const instanceBytes = instanceFloats * 4

// Renderer рисует спрайты батчем. владеет квадом, буфером инстансов и пайплайном
// не потокобезопасен
type Renderer struct {
	dev       *gpu.Device
	quad      *gpu.Buffer
	instances *gpu.Buffer
	vs        *gpu.Shader
	fs        *gpu.Shader
	pipe      *gpu.Pipeline
	sampler   *gpu.Sampler

	scratch []float32
	count   int
	proj    vmath.Mat4

	// текстуры от DrawText живут до f.End
	frameTextures []*gpu.Texture
}

// New создаёт 2D-рендерер поверх устройства
func New(dev *gpu.Device) (*Renderer, error) {
	r := &Renderer{dev: dev}

	// единичный квад из двух треугольников, координаты [0,1]
	quad := []float32{
		0, 0, 1, 0, 0, 1,
		0, 1, 1, 0, 1, 1,
	}
	qb, err := dev.NewBuffer(uint64(len(quad)*4), gpu.BufferVertex, gpu.MemGPUToCPU)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r2d quad buffer", err)
	}
	if err := qb.Upload(0, gpu.PackF32(quad)); err != nil {
		return nil, err
	}
	r.quad = qb

	ib, err := dev.NewBuffer(uint64(maxInstances*instanceBytes),
		gpu.BufferVertex|gpu.BufferTransferDst, gpu.MemGPUToCPU)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r2d instances buffer", err)
	}
	r.instances = ib

	vs, err := dev.NewShaderGLSL(gpu.StageVertex, vertGLSL, "r2d_vert")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r2d vertex", err)
	}
	r.vs = vs
	fs, err := dev.NewShaderGLSL(gpu.StageFragment, fragGLSL, "r2d_frag")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r2d fragment", err)
	}
	r.fs = fs

	smp, err := dev.NewSampler(gpu.SamplerDesc{Linear: true, Mips: 1})
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r2d sampler", err)
	}
	r.sampler = smp

	pipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:         vs,
		Fragment:       fs,
		Stride:         8, // 2 float на вершину квада (per-vertex)
		InstanceStride: instanceBytes,
		Attrs: []gpu.VertexAttr{
			{Location: 0, Offset: 0, Format: gpu.AttrVec2},                  // quad pos, binding 0
			{Location: 1, Offset: 0, Format: gpu.AttrVec2, Instance: true},  // i_off
			{Location: 2, Offset: 8, Format: gpu.AttrVec2, Instance: true},  // i_size
			{Location: 3, Offset: 16, Format: gpu.AttrVec4, Instance: true}, // i_color
			{Location: 4, Offset: 32, Format: gpu.AttrVec4, Instance: true}, // i_uv
		},
		Cull:       gpu.CullNone,
		DepthTest:  false,
		DepthWrite: false,
		Blend:      gpu.BlendAlpha,
		PushSize:   64, // mat4
	})
	if err != nil {
		return nil, verr.Wrap(verr.CodePipeline, "r2d pipeline", err)
	}
	r.pipe = pipe

	r.scratch = make([]float32, 0, maxInstances*instanceFloats)
	return r, nil
}

// Close освобождает ресурсы рендерера
func (r *Renderer) Close() {
	if r.pipe != nil {
		r.pipe.Destroy()
	}
	if r.sampler != nil {
		r.sampler.Destroy()
	}
	if r.fs != nil {
		r.fs.Destroy()
	}
	if r.vs != nil {
		r.vs.Destroy()
	}
	if r.instances != nil {
		r.instances.Destroy()
	}
	if r.quad != nil {
		r.quad.Destroy()
	}
}

// SetProjection задаёт матрицу проекции
func (r *Renderer) SetProjection(p vmath.Mat4) {
	r.proj = p
}

// Begin сбрасывает батч
func (r *Renderer) Begin() {
	r.scratch = r.scratch[:0]
	r.count = 0
}

// Sprite описывает один спрайт
type Sprite struct {
	X, Y           float32 // позиция левого нижнего угла в мировых координатах
	W, H           float32 // размер
	R, G, B, A     float32 // цвет и альфа
	U0, V0, U1, V1 float32 // uv-прямоугольник текстуры [0,1]
}

// DrawSprite добавляет спрайт в батч. лишние спрайты отбрасываются
func (r *Renderer) DrawSprite(s Sprite) {
	if r.count >= maxInstances {
		return
	}
	r.scratch = append(r.scratch,
		s.X, s.Y,
		s.W, s.H,
		s.R, s.G, s.B, s.A,
		s.U0, s.V0, s.U1, s.V1,
	)
	r.count++
}

// draw отрисовывает батч в текущем кадре
// вызывай между Begin и End кадра
func (r *Renderer) Draw(f *gpu.Frame, tex *gpu.Texture) error {
	if r.count == 0 {
		return nil
	}
	if err := r.instances.Upload(0, gpu.PackF32(r.scratch)); err != nil {
		return err
	}
	e := f.Encoder()
	e.BindPipeline(r.pipe)
	e.PushConstants(0, gpu.PackF32(r.proj[:]))
	e.BindVertex(r.quad, 0, 0)
	e.BindVertex(r.instances, 0, 1)
	e.BindTexture(0, tex, r.sampler)
	e.Draw(6, uint32(r.count), 0, 0)
	return nil
}

// End освобождает текстуры текущего кадра
// вызывай после f.End
func (r *Renderer) End() {
	for _, t := range r.frameTextures {
		t.Destroy()
	}
	r.frameTextures = r.frameTextures[:0]
}
