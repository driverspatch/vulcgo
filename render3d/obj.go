// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// obj.go - загрузка геометрии Wavefront OBJ

package render3d

import (
	"bufio"
	"github.com/org-fe/vulcgo/verr"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/vmath"
)

type objVertex struct {
	p, n vmath.Vec3
	t    vmath.Vec2
}

func parseFloat(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func parseFaceIndex(s string, base, count int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	i, _ := strconv.Atoi(s)
	if i > 0 {
		return i - 1
	}
	if i < 0 {
		return count + i
	}
	_ = base
	return 0
}

// LoadOBJ читает OBJ и строит Mesh
func LoadOBJ(dev *gpu.Device, r io.Reader) (*Mesh, error) {
	verts, idx, err := parseOBJ(r)
	if err != nil {
		return nil, err
	}
	wide := len(verts)/vertFloats > 0xFFFF
	idxBytes := packIndices(idx, wide)
	mesh, err := NewMesh(dev, verts, idxBytes, uint32(len(idx)), wide)
	if err != nil {
		return nil, verr.Wrap(verr.CodeResource, "obj mesh", err)
	}
	return mesh, nil
}

// parseOBJFile открывает файл и парсит его (без GPU)
func parseOBJFile(path string) ([]float32, []uint32, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	return parseOBJ(f)
}

// packIndices упаковывает 32-битные индексы в 2- или 4-байтовый формат
func packIndices(idx []uint32, wide bool) []byte {
	if wide {
		b := make([]byte, len(idx)*4)
		for i, v := range idx {
			b[i*4] = byte(v)
			b[i*4+1] = byte(v >> 8)
			b[i*4+2] = byte(v >> 16)
			b[i*4+3] = byte(v >> 24)
		}
		return b
	}
	b := make([]byte, len(idx)*2)
	for i, v := range idx {
		b[i*2] = byte(v)
		b[i*2+1] = byte(v >> 8)
	}
	return b
}

// parseOBJ разбирает OBJ в interleaved вершины и индексы
func parseOBJ(r io.Reader) (verts []float32, idx []uint32, err error) {
	var positions []vmath.Vec3
	var normals []vmath.Vec3
	var uvs []vmath.Vec2

	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "v":
			positions = append(positions, vmath.V3(
				float32(parseFloat(fields[1])),
				float32(parseFloat(fields[2])),
				float32(parseFloat(fields[3]))))
		case "vn":
			normals = append(normals, vmath.V3(
				float32(parseFloat(fields[1])),
				float32(parseFloat(fields[2])),
				float32(parseFloat(fields[3]))))
		case "vt":
			uvs = append(uvs, vmath.V2(
				float32(parseFloat(fields[1])),
				float32(parseFloat(fields[2]))))
		case "f":
			var face []objVertex
			for _, tok := range fields[1:] {
				parts := strings.Split(tok, "/")
				pi := parseFaceIndex(parts[0], len(positions), len(positions))
				var nv vmath.Vec3
				if len(parts) > 2 && len(parts[2]) > 0 {
					nv = normals[parseFaceIndex(parts[2], len(normals), len(normals))]
				}
				var tv vmath.Vec2
				if len(parts) > 1 && len(parts[1]) > 0 {
					tv = uvs[parseFaceIndex(parts[1], len(uvs), len(uvs))]
				}
				face = append(face, objVertex{p: positions[pi], n: nv, t: tv})
			}
			for i := 1; i+1 < len(face); i++ {
				for _, v := range []objVertex{face[0], face[i], face[i+1]} {
					verts = append(verts,
						v.p.X, v.p.Y, v.p.Z,
						v.n.X, v.n.Y, v.n.Z,
						v.t.X, v.t.Y)
					idx = append(idx, uint32(len(verts)/vertFloats-1))
				}
			}
		}
	}
	if err := scan.Err(); err != nil {
		return nil, nil, err
	}
	if len(idx) == 0 {
		return nil, nil, verr.New(verr.CodeParse, "OBJ содержит 0 граней")
	}
	return verts, idx, nil
}

// LoadOBJFile загружает OBJ из файла синхронно
func LoadOBJFile(dev *gpu.Device, path string) (*Mesh, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LoadOBJ(dev, f)
}

// LoadOBJAsync разбирает OBJ в фоне и создаёт Mesh в основном потоке
func LoadOBJAsync(loader *gpu.Loader, dev *gpu.Device, path string) {
	loader.Go(path, func() (gpu.LoadFunc, error) {
		verts, idx, err := parseOBJFile(path)
		if err != nil {
			return nil, err
		}
		return func(_ *gpu.Device) (any, error) {
			wide := len(verts)/vertFloats > 0xFFFF
			idxBytes := packIndices(idx, wide)
			return NewMesh(dev, verts, idxBytes, uint32(len(idx)), wide)
		}, nil
	})
}
