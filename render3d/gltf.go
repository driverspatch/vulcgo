// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// gltf.go - загрузка glTF 2.0 и glb

package render3d

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"github.com/org-fe/vulcgo/verr"
	"io"
	"math"
	"os"
	"strings"
	"unsafe"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/vmath"
)

// glTF JSON-схема
type gltfDoc struct {
	Scene       int             `json:"scene"`
	Scenes      []gltfScene     `json:"scenes"`
	Nodes       []gltfNode      `json:"nodes"`
	Meshes      []gltfMesh      `json:"meshes"`
	Accessors   []gltfAccessor  `json:"accessors"`
	BufferViews []gltfBufView   `json:"bufferViews"`
	Buffers     []gltfBuffer    `json:"buffers"`
	Materials   []gltfMaterial  `json:"materials"`
	Images      []gltfImage     `json:"images"`
	Textures    []gltfTexture   `json:"textures"`
	Skins       []gltfSkin      `json:"skins"`
	Animations  []gltfAnimation `json:"animations"`
}

type gltfScene struct {
	Nodes []int `json:"nodes"`
}
type gltfNode struct {
	Mesh        int       `json:"mesh"`
	Skin        int       `json:"skin"`
	Children    []int     `json:"children"`
	Matrix      []float64 `json:"matrix"`
	Translation []float64 `json:"translation"`
	Rotation    []float64 `json:"rotation"`
	Scale       []float64 `json:"scale"`
	Weights     []float64 `json:"weights"`
}
type gltfMesh struct {
	Primitives []gltfPrim `json:"primitives"`
}
type gltfSkin struct {
	InverseBindMatrices int   `json:"inverseBindMatrices"`
	Joints              []int `json:"joints"`
	Skeleton            int   `json:"skeleton"`
}
type gltfAnimation struct {
	Channels []gltfAnimChannel `json:"channels"`
	Samplers []gltfAnimSampler `json:"samplers"`
}
type gltfAnimChannel struct {
	Sampler int            `json:"sampler"`
	Target  gltfAnimTarget `json:"target"`
}
type gltfAnimTarget struct {
	Node int    `json:"node"`
	Path string `json:"path"` // translation | rotation | scale | weights
}
type gltfAnimSampler struct {
	Input         int    `json:"input"`
	Output        int    `json:"output"`
	Interpolation string `json:"interpolation"` // LINEAR | STEP | CUBICSPLINE
}
type gltfPrim struct {
	Attributes map[string]int `json:"attributes"`
	Indices    int            `json:"indices"`
	Material   int            `json:"material"`
	Mode       int            `json:"mode"`
}
type gltfAccessor struct {
	BufferView    int    `json:"bufferView"`
	ComponentType int    `json:"componentType"`
	Count         int    `json:"count"`
	Type          string `json:"type"`
	ByteOffset    int    `json:"byteOffset"`
}
type gltfBufView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
}
type gltfBuffer struct {
	URI        string `json:"uri"`
	ByteLength int    `json:"byteLength"`
}
type gltfMaterial struct {
	PBRMetallicRoughness struct {
		BaseColorTexture struct {
			Index int `json:"index"`
		} `json:"baseColorTexture"`
		BaseColorFactor []float64 `json:"baseColorFactor"`
	} `json:"pbrMetallicRoughness"`
}
type gltfImage struct {
	URI        string `json:"uri"`
	BufferView int    `json:"bufferView"`
}
type gltfTexture struct {
	Source int `json:"source"`
}

const (
	ctByte   = 5120
	ctUbyte  = 5121
	ctShort  = 5122
	ctUshort = 5123
	ctUint   = 5125
	ctFloat  = 5126
)

// Part один mesh с моделью и текстурой
type Part struct {
	Mesh    *Mesh
	Model   vmath.Mat4
	Texture *gpu.Texture // может быть nil
	Color   vmath.Vec4
	Skin    *Skin // не-nil, если меsh скелетный
}

// Skin скелет mesh с bind матрицами и суставами
type Skin struct {
	Joints        []int        // node indices
	InverseBind   []vmath.Mat4 // len == len(Joints)
	jointMatrices []vmath.Mat4 // вычисляются на каждом кадре
	jointData     []byte       // переиспользуемый буфер для SSBO (len Joints * 64)
	jointsBuf     *gpu.Buffer  // SSBO с матрицами (len Joints * 64)
	dev           *gpu.Device
}

// Model - загруженная glTF сцена
type Model struct {
	Parts      []*Part
	Animations []Animation
	nodes      []nodeLocal // локальные TRS всех узлов сцены
	skins      []*Skin
	dev        *gpu.Device
}

// nodeLocal - локальная трансформа узла (для анимаций и сборки скелета)
type nodeLocal struct {
	translation vmath.Vec3
	rotation    vmath.Quat
	scale       vmath.Vec3
	matrix      vmath.Mat4 // если задана явная matrix
	hasMatrix   bool
	children    []int
	jointOf     int // индекс в skin.Joints, если узел сустав (иначе -1)
}

// Destroy освобождает все ресурсы модели
func (m *Model) Destroy() {
	for _, p := range m.Parts {
		if p.Mesh != nil {
			p.Mesh.Destroy()
		}
		if p.Texture != nil {
			p.Texture.Destroy()
		}
	}
	for _, s := range m.skins {
		if s.jointsBuf != nil {
			s.jointsBuf.Destroy()
		}
	}
}

// parseGLTFDoc разбирает JSON-часть .gltf/.glb без создания GPU-ресурсов
func parseGLTFDoc(raw []byte) (*gltfDoc, error) {
	doc := &gltfDoc{}
	if len(raw) > 4 && string(raw[0:4]) == "glTF" {
		if len(raw) >= 20 && string(raw[12:16]) == "JSON" {
			jlen := int(binary.LittleEndian.Uint32(raw[8:12]))
			if err := json.Unmarshal(raw[20:20+jlen], doc); err != nil {
				return nil, verr.Wrap(verr.CodeParse, "glb json", err)
			}
			return doc, nil
		}
	}
	if err := json.Unmarshal(raw, doc); err != nil {
		return nil, verr.Wrap(verr.CodeParse, "gltf json", err)
	}
	return doc, nil
}

// LoadGLTFFile загружает сцену из файла .gltf/.glb синхронно
// Алиас для LoadGLTF (единый Load/LoadFile/LoadAsync паттерн)
func LoadGLTFFile(dev *gpu.Device, path string) (*Model, error) {
	return LoadGLTF(dev, path)
}

// LoadGLTF загружает сцену из .gltf/.glb синхронно
func LoadGLTF(dev *gpu.Device, path string) (*Model, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, verr.Wrap(verr.CodeIO, "gltf read", err)
	}
	base := path[:strings.LastIndex(path, "/")+1]
	doc, err := parseGLTFDoc(raw)
	if err != nil {
		return nil, err
	}

	buffers, err := loadBuffers(doc, raw, base)
	if err != nil {
		return nil, err
	}

	texByIndex := make(map[int]*gpu.Texture)
	// изображения -> текстуры (синхронно)
	for i, img := range doc.Images {
		var data []byte
		if img.BufferView >= 0 && img.BufferView < len(doc.BufferViews) {
			bv := doc.BufferViews[img.BufferView]
			data = buffers[bv.Buffer][bv.ByteOffset : bv.ByteOffset+bv.ByteLength]
		} else if img.URI != "" {
			if strings.HasPrefix(img.URI, "data:") {
				data, err = decodeDataURI(img.URI)
				if err != nil {
					return nil, err
				}
			} else {
				data, err = os.ReadFile(base + img.URI)
				if err != nil {
					return nil, verr.Wrap(verr.CodeIO, "gltf read image", err)
				}
			}
		}
		if len(data) == 0 {
			continue
		}
		tex, err := gpu.LoadTexture(dev, bytesReader(data), 1)
		if err != nil {
			return nil, verr.Wrapf(verr.CodeParse, err, "image %d", i)
		}
		// сопоставим texture->image
		for ti, t := range doc.Textures {
			if t.Source == i {
				texByIndex[ti] = tex
			}
		}
	}

	model := &Model{dev: dev}
	scene := 0
	if doc.Scene >= 0 && doc.Scene < len(doc.Scenes) {
		scene = doc.Scene
	}

	// строим локальные транзиторы узлов (для анимаций и сборки скелета)
	model.nodes = make([]nodeLocal, len(doc.Nodes))
	for i, n := range doc.Nodes {
		nl := nodeLocal{
			translation: vmath.V3(0, 0, 0),
			rotation:    vmath.Quat{W: 1},
			scale:       vmath.V3(1, 1, 1),
			children:    n.Children,
			jointOf:     -1,
		}
		if len(n.Translation) == 3 {
			nl.translation = vmath.V3(float32(n.Translation[0]), float32(n.Translation[1]), float32(n.Translation[2]))
		}
		if len(n.Scale) == 3 {
			nl.scale = vmath.V3(float32(n.Scale[0]), float32(n.Scale[1]), float32(n.Scale[2]))
		}
		if len(n.Rotation) == 4 {
			nl.rotation = vmath.Quat{X: float32(n.Rotation[0]), Y: float32(n.Rotation[1]), Z: float32(n.Rotation[2]), W: float32(n.Rotation[3])}
		}
		if len(n.Matrix) == 16 {
			for k := 0; k < 16; k++ {
				nl.matrix[k] = float32(n.Matrix[k])
			}
			nl.hasMatrix = true
		}
		model.nodes[i] = nl
	}

	// скины
	for _, sk := range doc.Skins {
		s := &Skin{
			Joints:        sk.Joints,
			InverseBind:   make([]vmath.Mat4, len(sk.Joints)),
			jointMatrices: make([]vmath.Mat4, len(sk.Joints)),
			dev:           dev,
		}
		if sk.InverseBindMatrices >= 0 && sk.InverseBindMatrices < len(doc.Accessors) {
			acc := doc.Accessors[sk.InverseBindMatrices]
			bv := doc.BufferViews[acc.BufferView]
			readVecs(buffers, bv, acc, 16, func(i int, v []float32) {
				var m vmath.Mat4
				copy(m[:], v)
				s.InverseBind[i] = m
			})
		}
		// создаём SSBO под матрицы суставов
		if len(s.Joints) > 0 {
			buf, err := dev.NewBuffer(uint64(len(s.Joints)*64), gpu.BufferStorage|gpu.BufferTransferDst, gpu.MemGPU)
			if err == nil {
				s.jointsBuf = buf
			}
		}
		// помечаем узлы-суставы
		for ji, nodeIdx := range sk.Joints {
			if nodeIdx >= 0 && nodeIdx < len(model.nodes) {
				model.nodes[nodeIdx].jointOf = ji
			}
		}
		model.skins = append(model.skins, s)
	}

	// анимации
	for _, a := range doc.Animations {
		anim := Animation{}
		for _, s := range a.Samplers {
			sam := animSampler{interp: s.Interpolation}
			if s.Input >= 0 && s.Input < len(doc.Accessors) {
				acc := doc.Accessors[s.Input]
				bv := doc.BufferViews[acc.BufferView]
				sam.input = readVec1(buffers, bv, acc)
			}
			if s.Output >= 0 && s.Output < len(doc.Accessors) {
				acc := doc.Accessors[s.Output]
				bv := doc.BufferViews[acc.BufferView]
				sam.comp = compCount(acc.Type)
				sam.output = readVecN(buffers, bv, acc, sam.comp)
			}
			anim.Samplers = append(anim.Samplers, sam)
		}
		for _, ch := range a.Channels {
			anim.Channels = append(anim.Channels, animChannel{
				node:    ch.Target.Node,
				path:    ch.Target.Path,
				sampler: ch.Sampler,
			})
		}
		model.Animations = append(model.Animations, anim)
	}

	// обход сцены, сборка меsh-частей
	var visit func(idx int, parent vmath.Mat4)
	visit = func(idx int, parent vmath.Mat4) {
		if idx < 0 || idx >= len(doc.Nodes) {
			return
		}
		n := doc.Nodes[idx]
		local := nodeMatrix(n)
		world := parent.Mul(local)
		if n.Mesh >= 0 && n.Mesh < len(doc.Meshes) {
			for _, pr := range doc.Meshes[n.Mesh].Primitives {
				part, err := buildPart(dev, doc, buffers, pr, world, texByIndex, n, model)
				if err != nil {
					continue
				}
				model.Parts = append(model.Parts, part)
			}
		}
		for _, c := range n.Children {
			visit(c, world)
		}
	}
	if scene < len(doc.Scenes) {
		for _, n := range doc.Scenes[scene].Nodes {
			visit(n, vmath.Identity())
		}
	} else {
		for i := range doc.Nodes {
			visit(i, vmath.Identity())
		}
	}
	if len(model.Parts) == 0 {
		return nil, verr.New(verr.CodeNotFound, "gltf: Сцена не содержит меsh-частей")
	}
	// инициализируем суставы на t=0
	if err := model.Update(0); err != nil {
		return nil, err
	}
	return model, nil
}

// compCount возвращает число компонент по glTF type
func compCount(t string) int {
	switch t {
	case "SCALAR":
		return 1
	case "VEC2":
		return 2
	case "VEC3":
		return 3
	case "VEC4", "MAT2":
		return 4
	case "MAT3":
		return 9
	case "MAT4":
		return 16
	}
	return 4
}

func readVec1(buffers [][]byte, bv gltfBufView, acc gltfAccessor) []float32 {
	out := make([]float32, acc.Count)
	readVecs(buffers, bv, acc, 1, func(i int, v []float32) { out[i] = v[0] })
	return out
}

func readVecN(buffers [][]byte, bv gltfBufView, acc gltfAccessor, n int) []float32 {
	out := make([]float32, acc.Count*n)
	readVecs(buffers, bv, acc, n, func(i int, v []float32) {
		copy(out[i*n:i*n+n], v)
	})
	return out
}

// skinnedVertFloats - layout skinned-вершины: pos3+norm3+uv2+joints4+weights4
const skinnedVertFloats = 16

func buildPart(dev *gpu.Device, doc *gltfDoc, buffers [][]byte, pr gltfPrim, world vmath.Mat4, texByIndex map[int]*gpu.Texture, n gltfNode, model *Model) (*Part, error) {
	pos := doc.Accessors[pr.Attributes["POSITION"]]
	norm, hasN := pr.Attributes["NORMAL"]
	uv, hasUV := pr.Attributes["TEXCOORD_0"]
	jointsAttr, hasJoints := pr.Attributes["JOINTS_0"]
	weightsAttr, hasWeights := pr.Attributes["WEIGHTS_0"]
	idxAcc := doc.Accessors[pr.Indices]
	skinned := hasJoints && hasWeights

	nv := pos.Count
	var verts []float32
	if skinned {
		verts = make([]float32, nv*skinnedVertFloats)
	} else {
		verts = make([]float32, nv*vertFloats)
	}
	vf := vertFloats
	if skinned {
		vf = skinnedVertFloats
	}
	readVecs(buffers, doc.BufferViews[pos.BufferView], pos, 3, func(i int, v []float32) {
		verts[i*vf+0] = v[0]
		verts[i*vf+1] = v[1]
		verts[i*vf+2] = v[2]
	})
	if hasN {
		na := doc.Accessors[norm]
		readVecs(buffers, doc.BufferViews[na.BufferView], na, 3, func(i int, v []float32) {
			verts[i*vf+3] = v[0]
			verts[i*vf+4] = v[1]
			verts[i*vf+5] = v[2]
		})
	}
	if hasUV {
		ua := doc.Accessors[uv]
		readVecs(buffers, doc.BufferViews[ua.BufferView], ua, 2, func(i int, v []float32) {
			verts[i*vf+6] = v[0]
			verts[i*vf+7] = v[1]
		})
	}
	if skinned {
		ja := doc.Accessors[jointsAttr]
		wa := doc.Accessors[weightsAttr]
		readVecs(buffers, doc.BufferViews[ja.BufferView], ja, 4, func(i int, v []float32) {
			verts[i*vf+8] = v[0]
			verts[i*vf+9] = v[1]
			verts[i*vf+10] = v[2]
			verts[i*vf+11] = v[3]
		})
		readVecs(buffers, doc.BufferViews[wa.BufferView], wa, 4, func(i int, v []float32) {
			verts[i*vf+12] = v[0]
			verts[i*vf+13] = v[1]
			verts[i*vf+14] = v[2]
			verts[i*vf+15] = v[3]
		})
	}

	// индексы
	var idxBytes []byte
	wide := false
	switch idxAcc.ComponentType {
	case ctUshort:
		idxBytes = make([]byte, idxAcc.Count*2)
		readShorts(buffers, doc.BufferViews[idxAcc.BufferView], idxAcc, func(i int, v uint16) {
			idxBytes[i*2] = byte(v)
			idxBytes[i*2+1] = byte(v >> 8)
		})
	case ctUint:
		wide = true
		idxBytes = make([]byte, idxAcc.Count*4)
		readUints(buffers, doc.BufferViews[idxAcc.BufferView], idxAcc, func(i int, v uint32) {
			idxBytes[i*4] = byte(v)
			idxBytes[i*4+1] = byte(v >> 8)
			idxBytes[i*4+2] = byte(v >> 16)
			idxBytes[i*4+3] = byte(v >> 24)
		})
	case ctUbyte:
		idxBytes = make([]byte, idxAcc.Count)
		readVecs(buffers, doc.BufferViews[idxAcc.BufferView], idxAcc, 1, func(i int, v []float32) {
			idxBytes[i] = byte(v[0])
		})
	default:
		return nil, verr.Newf(verr.CodeUnsupported, "gltf: неподдерживаемый тип индексов %d", idxAcc.ComponentType)
	}

	mesh, err := NewMesh(dev, verts, idxBytes, uint32(idxAcc.Count), wide)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "gltf mesh", err)
	}
	part := &Part{Mesh: mesh, Model: world}
	if skinned && n.Skin >= 0 && n.Skin < len(model.skins) {
		part.Skin = model.skins[n.Skin]
	}
	if pr.Material >= 0 && pr.Material < len(doc.Materials) {
		m := doc.Materials[pr.Material]
		if m.PBRMetallicRoughness.BaseColorTexture.Index >= 0 {
			part.Texture = texByIndex[m.PBRMetallicRoughness.BaseColorTexture.Index]
		}
		f := m.PBRMetallicRoughness.BaseColorFactor
		if len(f) == 4 {
			part.Color = vmath.V4(float32(f[0]), float32(f[1]), float32(f[2]), float32(f[3]))
		} else {
			part.Color = vmath.V4(1, 1, 1, 1)
		}
	} else {
		part.Color = vmath.V4(1, 1, 1, 1)
	}
	return part, nil
}

func nodeMatrix(n gltfNode) vmath.Mat4 {
	if len(n.Matrix) == 16 {
		var m vmath.Mat4
		for i := 0; i < 16; i++ {
			m[i] = float32(n.Matrix[i])
		}
		return m
	}
	t := vmath.V3(0, 0, 0)
	if len(n.Translation) == 3 {
		t = vmath.V3(float32(n.Translation[0]), float32(n.Translation[1]), float32(n.Translation[2]))
	}
	s := vmath.V3(1, 1, 1)
	if len(n.Scale) == 3 {
		s = vmath.V3(float32(n.Scale[0]), float32(n.Scale[1]), float32(n.Scale[2]))
	}
	rot := vmath.Quat{W: 1}
	if len(n.Rotation) == 4 {
		rot = vmath.Quat{
			X: float32(n.Rotation[0]),
			Y: float32(n.Rotation[1]),
			Z: float32(n.Rotation[2]),
			W: float32(n.Rotation[3]),
		}
	}
	return vmath.Translation(t).Mul(rot.ToMat4()).Mul(vmath.Scaling(s))
}

// Animation - каналы/сэмплеры glTF анимации
type Animation struct {
	Channels []animChannel
	Samplers []animSampler
}

type animChannel struct {
	node    int
	path    string // translation | rotation | scale | weights
	sampler int
}

type animSampler struct {
	input  []float32
	output []float32
	interp string // LINEAR | STEP | CUBICSPLINE
	comp   int    // компонент на кадр: 3 (vec3), 4 (quat/vec4)
}

// localMatrix вычисляет локальную матрицу узла из TRS
func (nl nodeLocal) localMatrix() vmath.Mat4 {
	if nl.hasMatrix {
		return nl.matrix
	}
	return vmath.Translation(nl.translation).Mul(nl.rotation.ToMat4()).Mul(vmath.Scaling(nl.scale))
}

// animate вычисляет суставные матрицы на время t (секунды) и заливает их в SSBO
// псевдоним для Update (имя ближе к семантике анимации)
func (m *Model) Animate(t float32) error {
	return m.Update(t)
}

// objects собирает список Object для рендера из частей модели. матрица модели
// берётся из Part.Model (мировая трансформа меsh-узла), Skin из Part.Skin
func (m *Model) Objects() []Object {
	out := make([]Object, 0, len(m.Parts))
	for _, p := range m.Parts {
		out = append(out, Object{
			Mesh:    p.Mesh,
			Model:   p.Model,
			Color:   p.Color,
			Texture: p.Texture,
			Skin:    p.Skin,
		})
	}
	return out
}

// update вычисляет суставные матрицы на время t (секунды) и заливает их в SSBO
// если у модели нет анимаций, используются статичные локальные транзиторы узлов
func (m *Model) Update(t float32) error {
	// применяем анимацию к локальным TRS узлов (копия базовых)
	local := make([]nodeLocal, len(m.nodes))
	copy(local, m.nodes)
	for _, a := range m.Animations {
		for _, ch := range a.Channels {
			s := a.Samplers[ch.sampler]
			var tv [4]float32
			switch s.interp {
			case "STEP":
				tv = sampleStep(s, t)
			case "CUBICSPLINE":
				tv = sampleCubic(s, t)
			default:
				tv = sampleLinear(s, t)
			}
			switch ch.path {
			case "translation":
				local[ch.node].translation = vmath.V3(tv[0], tv[1], tv[2])
			case "rotation":
				local[ch.node].rotation = vmath.Quat{X: tv[0], Y: tv[1], Z: tv[2], W: tv[3]}
			case "scale":
				local[ch.node].scale = vmath.V3(tv[0], tv[1], tv[2])
			}
		}
	}

	// мировые матрицы узлов (обход от корней)
	world := make([]vmath.Mat4, len(local))
	var compute func(idx int, parent vmath.Mat4)
	compute = func(idx int, parent vmath.Mat4) {
		if idx < 0 || idx >= len(local) {
			return
		}
		lm := local[idx].localMatrix()
		world[idx] = parent.Mul(lm)
		for _, c := range local[idx].children {
			compute(c, world[idx])
		}
	}
	for i := range local {
		isChild := false
		for j := range local {
			for _, c := range local[j].children {
				if c == i {
					isChild = true
				}
			}
		}
		if !isChild {
			compute(i, vmath.Identity())
		}
	}

	// считаем матрицу каждого сустава из world и inverse bind
	for _, s := range m.skins {
		if len(s.Joints) == 0 {
			continue
		}
		for j, nodeIdx := range s.Joints {
			if nodeIdx < 0 || nodeIdx >= len(world) {
				continue
			}
			s.jointMatrices[j] = world[nodeIdx].Mul(s.InverseBind[j])
		}
		if s.jointsBuf != nil {
			need := len(s.jointMatrices) * 64
			if cap(s.jointData) < need {
				s.jointData = make([]byte, need)
			}
			data := s.jointData[:need]
			for j, mtx := range s.jointMatrices {
				mtx.ToSlice(unsafeByteSliceToFloat32(data[j*64 : j*64+64]))
			}
			if err := s.jointsBuf.Upload(0, data); err != nil {
				return err
			}
		}
	}
	return nil
}

func sampleLinear(s animSampler, t float32) [4]float32 {
	if len(s.input) == 0 {
		return [4]float32{}
	}
	if t <= s.input[0] {
		return readOut(s, 0)
	}
	if t >= s.input[len(s.input)-1] {
		return readOut(s, len(s.input)-1)
	}
	// бинарный поиск сегмента
	i := 0
	for i < len(s.input)-1 && s.input[i+1] < t {
		i++
	}
	f := (t - s.input[i]) / (s.input[i+1] - s.input[i])
	return lerpOut(s, i, f)
}

func sampleStep(s animSampler, t float32) [4]float32 {
	if len(s.input) == 0 {
		return [4]float32{}
	}
	i := 0
	for i < len(s.input)-1 && s.input[i+1] <= t {
		i++
	}
	return readOut(s, i)
}

func sampleCubic(s animSampler, t float32) [4]float32 {
	// cUBICSPLINE: output = [in-tangent, value, out-tangent] на каждый ключ,
	// stride = 3*comp элементов. интерполяция кубическим сплайном Хермита
	if len(s.input) == 0 {
		return [4]float32{}
	}
	if t <= s.input[0] {
		return readCubicValue(s, 0)
	}
	if t >= s.input[len(s.input)-1] {
		last := len(s.input) - 1
		return readCubicValue(s, last)
	}
	i := 0
	for i < len(s.input)-1 && s.input[i+1] < t {
		i++
	}
	span := s.input[i+1] - s.input[i]
	f := (t - s.input[i]) / span
	return hermiteOut(s, i, f)
}

// readOut читает значение ключа i для LINEAR/STEP (stride = comp)
func readOut(s animSampler, i int) [4]float32 {
	o := i * s.comp
	var v [4]float32
	for c := 0; c < s.comp && c < 4; c++ {
		v[c] = s.output[o+c]
	}
	return v
}

// readCubicValue читает value (средний элемент тройки) ключа i для CUBICSPLINE
func readCubicValue(s animSampler, i int) [4]float32 {
	o := i*(3*s.comp) + s.comp // in-tangent, value, out-tangent -> value
	var v [4]float32
	for c := 0; c < s.comp && c < 4; c++ {
		v[c] = s.output[o+c]
	}
	return v
}
func hermiteOut(s animSampler, i int, f float32) [4]float32 {
	// базы Эрмита
	f2 := f * f
	f3 := f2 * f
	h00 := 2*f3 - 3*f2 + 1
	h10 := f3 - 2*f2 + f
	h01 := -2*f3 + 3*f2
	h11 := f3 - f2
	var v [4]float32
	for c := 0; c < s.comp && c < 4; c++ {
		base := i * (3 * s.comp)
		p0 := s.output[base+1*s.comp+c] // value[i]
		m0 := s.output[base+2*s.comp+c] // out-tangent[i]
		p1 := s.output[base+4*s.comp+c] // value[i+1]
		m1 := s.output[base+3*s.comp+c] // in-tangent[i+1]
		v[c] = h00*p0 + h10*m0 + h01*p1 + h11*m1
	}
	return v
}

func lerpOut(s animSampler, i int, f float32) [4]float32 {
	a := readOut(s, i)
	b := readOut(s, i+1)
	var v [4]float32
	for c := 0; c < s.comp && c < 4; c++ {
		v[c] = a[c] + (b[c]-a[c])*f
	}
	return v
}

func loadBuffers(doc *gltfDoc, raw []byte, base string) ([][]byte, error) {
	out := make([][]byte, len(doc.Buffers))
	for i, b := range doc.Buffers {
		if strings.HasPrefix(b.URI, "data:") {
			data, err := decodeDataURI(b.URI)
			if err != nil {
				return nil, err
			}
			out[i] = data
		} else if b.URI == "" {
			// встроенный в .glb bin-чанк
			if len(raw) > 4 && string(raw[0:4]) == "glTF" {
				// bin chunk идёт после JSON chunk
				jlen := int(binary.LittleEndian.Uint32(raw[8:12]))
				// смещение bin chunk: 20 + jlen, выровнено до 4
				off := 20 + jlen
				for off%4 != 0 {
					off++
				}
				if off+4 < len(raw) && string(raw[off:off+4]) == "BIN\000" {
					blen := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
					binStart := off + 8
					out[i] = raw[binStart : binStart+blen]
				}
			}
		} else {
			data, err := os.ReadFile(base + b.URI)
			if err != nil {
				return nil, verr.Wrap(verr.CodeIO, "gltf read buffer", err)
			}
			out[i] = data
		}
	}
	return out, nil
}

func decodeDataURI(uri string) ([]byte, error) {
	comma := strings.Index(uri, ",")
	if comma < 0 {
		return nil, verr.New(verr.CodeInvalid, "bad data uri")
	}
	meta := uri[5:comma] // после "data:"
	if !strings.Contains(meta, "base64") {
		return nil, verr.New(verr.CodeUnsupported, "data uri без base64 не поддерживается")
	}
	return base64.StdEncoding.DecodeString(uri[comma+1:])
}

func readShorts(buffers [][]byte, bv gltfBufView, acc gltfAccessor, fn func(i int, v uint16)) {
	data := buffers[bv.Buffer]
	base := bv.ByteOffset + acc.ByteOffset
	for i := 0; i < acc.Count; i++ {
		off := base + i*2
		fn(i, binary.LittleEndian.Uint16(data[off:off+2]))
	}
}

func readUints(buffers [][]byte, bv gltfBufView, acc gltfAccessor, fn func(i int, v uint32)) {
	data := buffers[bv.Buffer]
	base := bv.ByteOffset + acc.ByteOffset
	for i := 0; i < acc.Count; i++ {
		off := base + i*4
		fn(i, binary.LittleEndian.Uint32(data[off:off+4]))
	}
}

func float32FromBits(b uint32) float32 {
	return math.Float32frombits(b)
}

// unsafeByteSliceToFloat32 интерпретирует срез байт как []float32 без копия
func unsafeByteSliceToFloat32(b []byte) []float32 {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Slice((*float32)(unsafe.Pointer(&b[0])), len(b)/4)
}

// componentSize возвращает размер в байтах компонента по GL-типу
func componentSize(ct int) int {
	switch ct {
	case ctByte, ctUbyte:
		return 1
	case ctShort, ctUshort:
		return 2
	case ctUint, ctFloat:
		return 4
	}
	return 4
}

// readVecs читает vec-атрибуты произвольного компонентного типа. n: число
// компонент на вершину (2, 3 или 4). fn получает уже преобразованные float
func readVecs(buffers [][]byte, bv gltfBufView, acc gltfAccessor, n int, fn func(i int, v []float32)) {
	data := buffers[bv.Buffer]
	base := bv.ByteOffset + acc.ByteOffset
	cs := componentSize(acc.ComponentType)
	stride := n * cs
	for i := 0; i < acc.Count; i++ {
		off := base + i*stride
		v := make([]float32, n)
		for c := 0; c < n; c++ {
			o := off + c*cs
			switch acc.ComponentType {
			case ctUbyte:
				v[c] = float32(data[o])
			case ctByte:
				v[c] = float32(int8(data[o]))
			case ctUshort:
				v[c] = float32(binary.LittleEndian.Uint16(data[o : o+2]))
			case ctShort:
				v[c] = float32(int16(binary.LittleEndian.Uint16(data[o : o+2])))
			case ctUint:
				v[c] = float32(binary.LittleEndian.Uint32(data[o : o+4]))
			case ctFloat:
				v[c] = float32FromBits(binary.LittleEndian.Uint32(data[o : o+4]))
			}
		}
		fn(i, v)
	}
}

func bytesReader(b []byte) io.Reader {
	return bytes.NewReader(b)
}

func LoadGLTFAsync(loader *gpu.Loader, dev *gpu.Device, path string) {
	loader.Go(path, func() (gpu.LoadFunc, error) {
		model, err := LoadGLTF(dev, path)
		if err != nil {
			return nil, err
		}
		return func(_ *gpu.Device) (any, error) {
			return model, nil
		}, nil
	})
}
