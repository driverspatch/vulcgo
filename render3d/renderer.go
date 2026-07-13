// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// renderer.go - 3d рендерер с тенями и skinning

package render3d

import (
	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/verr"
	"github.com/org-fe/vulcgo/vmath"
)

// layout вершины: position3 + normal3 + uv2
const vertFloats = 8
const vertBytes = vertFloats * 4

// layout UBO std140, размер 256 байт
//
//	mat4 u_viewproj        (offset 0)
//	mat4 u_light_vp        (offset 64)
//	vec4 u_light_dir       (offset 128)
//	vec4 u_light_color     (offset 144)
//	vec4 u_ambient         (offset 160)
//	vec4 u_shadow          (offset 176): xy = texel size, z = bias, w = enabled
const uboSize = 256

const vertGLSL = `#version 450
layout(location = 0) in vec3 a_pos;
layout(location = 1) in vec3 a_normal;
layout(location = 2) in vec2 a_uv;
layout(location = 0) out vec3 v_normal;
layout(location = 1) out vec2 v_uv;
layout(location = 2) out vec3 v_world;
layout(push_constant) uniform PC {
	mat4 u_model;
	vec4 u_color;
} pc;
layout(binding = 0) uniform UBO {
	mat4 u_viewproj;
	mat4 u_light_vp;
	vec4 u_light_dir;
	vec4 u_light_color;
	vec4 u_ambient;
	vec4 u_shadow;
} ubo;
void main() {
	v_normal = a_normal;
	v_uv = a_uv;
	vec4 world = pc.u_model * vec4(a_pos, 1.0);
	v_world = world.xyz;
	gl_Position = ubo.u_viewproj * world;
}
`

const fragGLSL = `#version 450
layout(location = 0) in vec3 v_normal;
layout(location = 1) in vec2 v_uv;
layout(location = 2) in vec3 v_world;
layout(location = 0) out vec4 out_color;
layout(binding = 1) uniform sampler2D u_tex;
layout(binding = 2) uniform sampler2DShadow u_shadow;
layout(push_constant) uniform PC {
	mat4 u_model;
	vec4 u_color;
} pc;
layout(binding = 0) uniform UBO {
	mat4 u_viewproj;
	mat4 u_light_vp;
	vec4 u_light_dir;
	vec4 u_light_color;
	vec4 u_ambient;
	vec4 u_shadow;
} ubo;
void main() {
	vec3 n = normalize(v_normal);
	float d = max(dot(n, normalize(-ubo.u_light_dir.xyz)), 0.0);
	vec3 lit = ubo.u_ambient.rgb + ubo.u_light_color.rgb * d;

	float shadow = 1.0;
	if (ubo.u_shadow.w > 0.5) {
		vec4 lp = ubo.u_light_vp * vec4(v_world, 1.0);
		vec3 sc = lp.xyz / lp.w * 0.5 + 0.5;
		sc.y = 1.0 - sc.y;
		if (sc.x > 0.0 && sc.x < 1.0 && sc.y > 0.0 && sc.y < 1.0 && sc.z < 1.0) {
			float bias = ubo.u_shadow.z;
			shadow = texture(u_shadow, vec3(sc.xy, sc.z - bias));
			shadow = mix(1.0, shadow, 0.75);
		}
	}

	vec4 base = texture(u_tex, v_uv) * pc.u_color;
	out_color = vec4(base.rgb * lit * shadow, base.a);
}
`

// shadowGLSL - вершинный шейдер shadow pass
const shadowGLSL = `#version 450
layout(location = 0) in vec3 a_pos;
layout(push_constant) uniform PC {
	mat4 u_model;
	vec4 u_color;
} pc;
layout(binding = 0) uniform UBO {
	mat4 u_viewproj;
	mat4 u_light_vp;
	vec4 u_light_dir;
	vec4 u_light_color;
	vec4 u_ambient;
	vec4 u_shadow;
} ubo;
void main() {
	gl_Position = ubo.u_light_vp * pc.u_model * vec4(a_pos, 1.0);
}
`

// skinVertGLSL - вершинный шейдер со skinning
const skinVertGLSL = `#version 450
layout(location = 0) in vec3 a_pos;
layout(location = 1) in vec3 a_normal;
layout(location = 2) in vec2 a_uv;
layout(location = 3) in vec4 a_joints;
layout(location = 4) in vec4 a_weights;
layout(location = 0) out vec3 v_normal;
layout(location = 1) out vec2 v_uv;
layout(push_constant) uniform PC {
	mat4 u_model;
	vec4 u_color;
} pc;
layout(binding = 0) uniform UBO {
	mat4 u_viewproj;
	mat4 u_light_vp;
	vec4 u_light_dir;
	vec4 u_light_color;
	vec4 u_ambient;
	vec4 u_shadow;
} ubo;
layout(std430, binding = 9) buffer Joints {
	mat4 u_joints[];
};
void main() {
	mat4 skin = u_joints[int(a_joints.x)] * a_weights.x
	           + u_joints[int(a_joints.y)] * a_weights.y
	           + u_joints[int(a_joints.z)] * a_weights.z
	           + u_joints[int(a_joints.w)] * a_weights.w;
	mat4 model = ubo.u_viewproj * pc.u_model * skin;
	gl_Position = model * vec4(a_pos, 1.0);
	v_normal = mat3(skin) * a_normal;
	v_uv = a_uv;
}
`

// skinShadowGLSL - shadow шейдер со skinning
const skinShadowGLSL = `#version 450
layout(location = 0) in vec3 a_pos;
layout(location = 3) in vec4 a_joints;
layout(location = 4) in vec4 a_weights;
layout(push_constant) uniform PC {
	mat4 u_model;
	vec4 u_color;
} pc;
layout(binding = 0) uniform UBO {
	mat4 u_viewproj;
	mat4 u_light_vp;
	vec4 u_light_dir;
	vec4 u_light_color;
	vec4 u_ambient;
	vec4 u_shadow;
} ubo;
layout(std430, binding = 9) buffer Joints {
	mat4 u_joints[];
};
void main() {
	mat4 skin = u_joints[int(a_joints.x)] * a_weights.x
	           + u_joints[int(a_joints.y)] * a_weights.y
	           + u_joints[int(a_joints.z)] * a_weights.z
	           + u_joints[int(a_joints.w)] * a_weights.w;
	gl_Position = ubo.u_light_vp * pc.u_model * skin * vec4(a_pos, 1.0);
}
`

// Renderer владеет ресурсами 3d сцены
type Renderer struct {
	dev     *gpu.Device
	vs      *gpu.Shader
	fs      *gpu.Shader
	svs     *gpu.Shader
	pipe    *gpu.Pipeline
	shadow  *gpu.Pipeline
	sampler *gpu.Sampler
	shadowS *gpu.Sampler
	ubo     *gpu.Buffer

	viewProj   vmath.Mat4
	lightVP    vmath.Mat4
	lightDir   vmath.Vec3
	lightCol   vmath.Vec3
	ambient    vmath.Vec3
	shadowOn   bool
	shadowRT   *gpu.RenderTarget
	shadowBias float32
	uboData    []byte

	skinVs     *gpu.Shader
	skinFs     *gpu.Shader
	skinPipe   *gpu.Pipeline
	skinShadow *gpu.Pipeline
}

// New создаёт 3D-рендерер поверх устройства
func New(dev *gpu.Device) (*Renderer, error) {
	r := &Renderer{dev: dev}
	r.lightDir = vmath.V3(0.4, -1.0, 0.6)
	r.lightCol = vmath.V3(1, 1, 1)
	r.ambient = vmath.V3(0.25, 0.25, 0.3)
	r.shadowBias = 0.0025

	vs, err := dev.NewShaderGLSL(gpu.StageVertex, vertGLSL, "r3d_vert")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r3d vertex", err)
	}
	r.vs = vs
	fs, err := dev.NewShaderGLSL(gpu.StageFragment, fragGLSL, "r3d_frag")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r3d fragment", err)
	}
	r.fs = fs
	svs, err := dev.NewShaderGLSL(gpu.StageVertex, shadowGLSL, "r3d_shadow")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r3d shadow", err)
	}
	r.svs = svs

	skinVs, err := dev.NewShaderGLSL(gpu.StageVertex, skinVertGLSL, "r3d_skin_vert")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r3d skin vertex", err)
	}
	r.skinVs = skinVs
	skinFs, err := dev.NewShaderGLSL(gpu.StageFragment, fragGLSL, "r3d_skin_frag")
	if err != nil {
		return nil, verr.Wrap(verr.CodeShader, "r3d skin fragment", err)
	}
	r.skinFs = skinFs

	smp, err := dev.NewSampler(gpu.SamplerDesc{Linear: true, Mips: 1})
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r3d sampler", err)
	}
	r.sampler = smp

	// compare-сэмплер для shadow map
	ssmp, err := dev.NewSampler(gpu.SamplerDesc{Linear: true, Mips: 1, Compare: int(gpu.CompareLEqual)})
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r3d shadow sampler", err)
	}
	r.shadowS = ssmp

	ubo, err := dev.NewBuffer(uboSize, gpu.BufferUniform|gpu.BufferTransferDst, gpu.MemGPUToCPU)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r3d ubo", err)
	}
	r.ubo = ubo

	attrs := []gpu.VertexAttr{
		{Location: 0, Offset: 0, Format: gpu.AttrVec3},
		{Location: 1, Offset: 12, Format: gpu.AttrVec3},
		{Location: 2, Offset: 24, Format: gpu.AttrVec2},
	}
	pipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:     vs,
		Fragment:   fs,
		Stride:     vertBytes,
		Attrs:      attrs,
		Cull:       gpu.CullBack,
		DepthTest:  true,
		DepthWrite: true,
		Blend:      gpu.BlendNone,
		PushSize:   80, // mat4 + vec4
	})
	if err != nil {
		return nil, verr.Wrap(verr.CodePipeline, "r3d pipeline", err)
	}
	r.pipe = pipe

	sp, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    svs,
		Stride:    vertBytes,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec3}},
		Cull:      gpu.CullFront,
		DepthTest: true,
		Blend:     gpu.BlendNone,
		PushSize:  80,
	})
	if err != nil {
		return nil, verr.Wrap(verr.CodePipeline, "r3d shadow pipeline", err)
	}
	r.shadow = sp

	skinAttrs := []gpu.VertexAttr{
		{Location: 0, Offset: 0, Format: gpu.AttrVec3},
		{Location: 1, Offset: 12, Format: gpu.AttrVec3},
		{Location: 2, Offset: 24, Format: gpu.AttrVec2},
		{Location: 3, Offset: 32, Format: gpu.AttrVec4},
		{Location: 4, Offset: 48, Format: gpu.AttrVec4},
	}
	skinPipe, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:     skinVs,
		Fragment:   skinFs,
		Stride:     skinnedVertFloats * 4,
		Attrs:      skinAttrs,
		Cull:       gpu.CullBack,
		DepthTest:  true,
		DepthWrite: true,
		Blend:      gpu.BlendNone,
		PushSize:   80,
	})
	if err != nil {
		return nil, verr.Wrap(verr.CodePipeline, "r3d skin pipeline", err)
	}
	r.skinPipe = skinPipe

	skinShadow, err := dev.NewPipeline(gpu.PipelineDesc{
		Vertex:    skinVs,
		Stride:    skinnedVertFloats * 4,
		Attrs:     []gpu.VertexAttr{{Location: 0, Offset: 0, Format: gpu.AttrVec3}, {Location: 3, Offset: 32, Format: gpu.AttrVec4}, {Location: 4, Offset: 48, Format: gpu.AttrVec4}},
		Cull:      gpu.CullFront,
		DepthTest: true,
		Blend:     gpu.BlendNone,
		PushSize:  80,
	})
	if err != nil {
		return nil, verr.Wrap(verr.CodePipeline, "r3d skin shadow pipeline", err)
	}
	r.skinShadow = skinShadow
	return r, nil
}

// Close освобождает ресурсы рендерера
func (r *Renderer) Close() {
	if r.shadowRT != nil {
		r.shadowRT.Destroy()
	}
	if r.shadow != nil {
		r.shadow.Destroy()
	}
	if r.shadowS != nil {
		r.shadowS.Destroy()
	}
	if r.skinPipe != nil {
		r.skinPipe.Destroy()
	}
	if r.skinShadow != nil {
		r.skinShadow.Destroy()
	}
	if r.skinFs != nil {
		r.skinFs.Destroy()
	}
	if r.skinVs != nil {
		r.skinVs.Destroy()
	}
	if r.pipe != nil {
		r.pipe.Destroy()
	}
	if r.sampler != nil {
		r.sampler.Destroy()
	}
	if r.ubo != nil {
		r.ubo.Destroy()
	}
	if r.fs != nil {
		r.fs.Destroy()
	}
	if r.svs != nil {
		r.svs.Destroy()
	}
	if r.vs != nil {
		r.vs.Destroy()
	}
}

// enableShadows включает генерацию shadow map размером w x h. Повторный
// вызов с другими размерами пересоздаёт таргет
func (r *Renderer) EnableShadows(w, h uint32) error {
	if r.shadowRT != nil {
		r.shadowRT.Destroy()
		r.shadowRT = nil
	}
	rt, err := r.dev.NewDepthTarget(w, h, gpu.FormatDepth32F)
	if err != nil {
		return verr.Wrap(verr.CodeResource, "r3d depth target", err)
	}
	r.shadowRT = rt
	r.shadowOn = true
	return nil
}

// DisableShadows выключает тени (основной пасс рисует без shadow-члена)
func (r *Renderer) DisableShadows() {
	r.shadowOn = false
}

// SetCamera задаёт view-projection матрицу камеры
func (r *Renderer) SetCamera(vp vmath.Mat4) {
	r.viewProj = vp
}

// setLight задаёт направленный свет, фоновую подсветку и матрицу light-view-proj
// (откуда строится shadow map). если lightVP нулевая, используется орто-проекция
// из lightDir
func (r *Renderer) SetLight(dir, color, ambient vmath.Vec3, lightVP vmath.Mat4) {
	r.lightDir = dir
	r.lightCol = color
	r.ambient = ambient
	r.lightVP = lightVP
}

// UpdateScene заливает UBO (view-proj + свет + тени) перед отрисовкой
func (r *Renderer) UpdateScene() error {
	d := make([]float32, uboSize/4)
	r.viewProj.ToSlice(d[0:16])
	r.lightVP.ToSlice(d[16:32])
	d[32] = r.lightDir.X
	d[33] = r.lightDir.Y
	d[34] = r.lightDir.Z
	d[35] = 0
	d[36] = r.lightCol.X
	d[37] = r.lightCol.Y
	d[38] = r.lightCol.Z
	d[39] = 0
	d[40] = r.ambient.X
	d[41] = r.ambient.Y
	d[42] = r.ambient.Z
	d[43] = 0
	// u_shadow: texel size, bias, enabled
	if r.shadowOn && r.shadowRT != nil {
		d[44] = 1.0 / float32(r.shadowRT.Width())
		d[45] = 1.0 / float32(r.shadowRT.Height())
		d[46] = r.shadowBias
		d[47] = 1
	} else {
		d[44], d[45], d[46], d[47] = 0, 0, 0, 0
	}
	r.uboData = gpu.PackF32(d)
	return r.ubo.Upload(0, r.uboData)
}

// Mesh - индексированная 3D-геометрия
type Mesh struct {
	dev     *gpu.Device
	vb      *gpu.Buffer
	ib      *gpu.Buffer
	indices uint32
	wide    bool
}

// NewMesh создаёт меsh из вершин (pos3+normal3+uv2 на вершину) и индексов
// Indices - 32-битные, если wide=true, иначе 16-битные
func NewMesh(dev *gpu.Device, vertices []float32, indices []byte, indexCount uint32, wide bool) (*Mesh, error) {
	if len(vertices)%vertFloats != 0 {
		return nil, errBadVerts
	}
	vb, err := dev.NewBuffer(uint64(len(vertices)*4), gpu.BufferVertex, gpu.MemGPUToCPU)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "r3d mesh vbo", err)
	}
	if err := vb.Upload(0, gpu.PackF32(vertices)); err != nil {
		vb.Destroy()
		return nil, err
	}
	ib, err := dev.NewBuffer(uint64(len(indices)), gpu.BufferIndex, gpu.MemGPUToCPU)
	if err != nil {
		vb.Destroy()
		return nil, verr.Wrap(verr.CodeResource, "r3d mesh ibo", err)
	}
	if err := ib.Upload(0, indices); err != nil {
		ib.Destroy()
		vb.Destroy()
		return nil, err
	}
	return &Mesh{dev: dev, vb: vb, ib: ib, indices: indexCount, wide: wide}, nil
}

// Destroy освобождает геометрию
func (m *Mesh) Destroy() {
	if m.ib != nil {
		m.ib.Destroy()
	}
	if m.vb != nil {
		m.vb.Destroy()
	}
}

// Indices возвращает число индексов в меshе
func (m *Mesh) Indices() uint32 { return m.indices }

// Object - параметры отрисовки одного меshа в кадре
type Object struct {
	Mesh    *Mesh
	Model   vmath.Mat4
	Color   vmath.Vec4
	Texture *gpu.Texture // опционально, nil = белая заглушка
	Skin    *Skin        // опционально, для скелетных меsh-ей
}

// draw отрисовывает объекты в текущий кадр (устаревший путь, auto-pass)
// для теней используй DrawGraph
func (r *Renderer) Draw(f *gpu.Frame, objs []Object) error {
	return r.drawInto(f.Encoder(), objs, nil, nil)
}

// drawGraph отрисовывает объекты через graph: опционально shadow pass в
// depth target, затем основной пасс в swapchain. тени семплируются в frag
func (r *Renderer) DrawGraph(g *graph.Graph, objs []Object) error {
	if r.shadowOn && r.shadowRT != nil {
		g.PassRenderTarget(r.shadowRT, func(e *gpu.Encoder) {
			e.BindUniform(r.ubo, 0, uboSize)
			for _, o := range objs {
				r.drawShadowPart(e, o)
			}
		})
		g.Frame().Encoder().TextureBarrier(r.shadowRT.Depth(),
			gpu.LayoutDepthStencilWrite, gpu.LayoutDepthStencilRead)
	}
	g.PassRender(func(e *gpu.Encoder) {
		r.DrawScene(e, objs)
	})
	return nil
}

// drawModel отрисовывает загруженную модель (с тенями) в swapchain через
// graph. хелпер вокруг DrawGraph(m.Objects())
func (r *Renderer) DrawModel(g *graph.Graph, m *Model) error {
	return r.DrawGraph(g, m.Objects())
}

// drawModelToTarget отрисовывает модель (с тенями) в offscreen-таргет t
// вместо swapchain. хелпер вокруг DrawToTarget(m.Objects())
func (r *Renderer) DrawModelToTarget(g *graph.Graph, t *gpu.RenderTarget, m *Model) error {
	return r.DrawToTarget(g, t, m.Objects())
}

// drawToTarget отрисовывает сцену (с тенями) в offscreen-таргет t вместо
// swapchain. используется post-processing конвейером (HDR target)
func (r *Renderer) DrawToTarget(g *graph.Graph, t *gpu.RenderTarget, objs []Object) error {
	if r.shadowOn && r.shadowRT != nil {
		g.PassRenderTarget(r.shadowRT, func(e *gpu.Encoder) {
			e.BindUniform(r.ubo, 0, uboSize)
			for _, o := range objs {
				r.drawShadowPart(e, o)
			}
		})
		g.Frame().Encoder().TextureBarrier(r.shadowRT.Depth(),
			gpu.LayoutDepthStencilWrite, gpu.LayoutDepthStencilRead)
	}
	g.PassRenderTarget(t, func(e *gpu.Encoder) {
		r.DrawScene(e, objs)
	})
	return nil
}

// drawShadowPart рисует один меsh в depth-pass (skinning при наличии Skin)
func (r *Renderer) drawShadowPart(e *gpu.Encoder, o Object) {
	if o.Mesh == nil {
		return
	}
	if o.Skin != nil && o.Skin.jointsBuf != nil {
		e.BindPipeline(r.skinShadow)
		e.BindJoints(o.Skin.jointsBuf)
	} else {
		e.BindPipeline(r.shadow)
	}
	r.pushModel(e, o)
	e.BindVertex(o.Mesh.vb, 0, 0)
	e.BindIndex(o.Mesh.ib, 0, o.Mesh.wide)
	e.DrawIndexed(o.Mesh.indices, 1, 0, 0, 0)
}

// drawScene рисует основной пасс в уже открытый render pass. кто-то другой
// должен открыть/закрыть PassRender/PassRenderTarget вокруг вызова
func (r *Renderer) DrawScene(e *gpu.Encoder, objs []Object) {
	e.BindUniform(r.ubo, 0, uboSize)
	var shadowTex *gpu.Texture
	if r.shadowOn && r.shadowRT != nil {
		shadowTex = r.shadowRT.Depth()
	}
	r.drawMainInto(e, objs, shadowTex)
}

func (r *Renderer) drawMainInto(e *gpu.Encoder, objs []Object, shadowTex *gpu.Texture) {
	for _, o := range objs {
		if o.Mesh == nil {
			continue
		}
		var tex *gpu.Texture
		if o.Texture != nil {
			tex = o.Texture
		} else {
			tex = r.dev.WhiteTexture()
		}
		if o.Skin != nil && o.Skin.jointsBuf != nil {
			e.BindPipeline(r.skinPipe)
			e.BindJoints(o.Skin.jointsBuf)
		} else {
			e.BindPipeline(r.pipe)
		}
		r.pushModel(e, o)
		e.BindVertex(o.Mesh.vb, 0, 0)
		e.BindIndex(o.Mesh.ib, 0, o.Mesh.wide)
		e.BindTexture(0, tex, r.sampler)
		if shadowTex != nil {
			e.BindTexture(1, shadowTex, r.shadowS)
		}
		e.DrawIndexed(o.Mesh.indices, 1, 0, 0, 0)
	}
}

func (r *Renderer) drawInto(e *gpu.Encoder, objs []Object, _ *gpu.Texture, _ *gpu.Sampler) error {
	r.drawMainInto(e, objs, nil)
	return nil
}

func (r *Renderer) pushModel(e *gpu.Encoder, o Object) {
	push := make([]float32, 20) // mat4(16) + vec4(4)
	o.Model.ToSlice(push[0:16])
	push[16] = o.Color.X
	push[17] = o.Color.Y
	push[18] = o.Color.Z
	push[19] = o.Color.W
	e.PushConstants(0, gpu.PackF32(push))
}
