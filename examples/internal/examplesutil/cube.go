// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// cube.go - куб для примеров

package examplesutil

import "github.com/org-fe/vulcgo/vmath"

// Cube возвращает вершины и индексы единичного куба
func Cube() (verts []float32, idx []uint16) {
	faces := []struct {
		n    vmath.Vec3
		orig vmath.Vec3
		u, v vmath.Vec3
	}{
		{vmath.V3(0, 0, 1), vmath.V3(-1, -1, 1), vmath.V3(2, 0, 0), vmath.V3(0, 2, 0)},
		{vmath.V3(0, 0, -1), vmath.V3(1, -1, -1), vmath.V3(-2, 0, 0), vmath.V3(0, 2, 0)},
		{vmath.V3(1, 0, 0), vmath.V3(1, -1, 1), vmath.V3(0, 0, -2), vmath.V3(0, 2, 0)},
		{vmath.V3(-1, 0, 0), vmath.V3(-1, -1, -1), vmath.V3(0, 0, 2), vmath.V3(0, 2, 0)},
		{vmath.V3(0, 1, 0), vmath.V3(-1, 1, 1), vmath.V3(2, 0, 0), vmath.V3(0, 0, -2)},
		{vmath.V3(0, -1, 0), vmath.V3(-1, -1, -1), vmath.V3(2, 0, 0), vmath.V3(0, 0, 2)},
	}
	uvs := []vmath.Vec2{vmath.V2(0, 0), vmath.V2(1, 0), vmath.V2(0, 1), vmath.V2(1, 1)}
	for _, fc := range faces {
		base := uint16(len(verts) / 8)
		for i := 0; i < 4; i++ {
			p := fc.orig.Add(fc.u.Mul(uvs[i].X - 0.5)).Add(fc.v.Mul(uvs[i].Y - 0.5))
			verts = append(verts, p.X, p.Y, p.Z, fc.n.X, fc.n.Y, fc.n.Z, uvs[i].X, uvs[i].Y)
		}
		idx = append(idx, base, base+1, base+2, base+1, base+3, base+2)
	}
	return
}
