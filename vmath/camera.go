// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// camera.go - видовые и проекционные матрицы

package vmath

import "math"

// LookAt строит правостороннюю видовую матрицу
func LookAt(eye, center, up Vec3) Mat4 {
	f := center.Sub(eye).Normalize()
	s := f.Cross(up).Normalize()
	u := s.Cross(f)

	return Mat4{
		s.X, u.X, -f.X, 0,
		s.Y, u.Y, -f.Y, 0,
		s.Z, u.Z, -f.Z, 0,
		-s.Dot(eye), -u.Dot(eye), f.Dot(eye), 1,
	}
}

// Perspective строит проекционную матрицу Vulkan
func Perspective(fovYRadians, aspect, near, far float32) Mat4 {
	f := 1.0 / float32(math.Tan(float64(fovYRadians)/2))
	nf := 1.0 / (near - far)

	return Mat4{
		f / aspect, 0, 0, 0,
		0, -f, 0, 0,
		0, 0, far * nf, -1,
		0, 0, far * near * nf, 0,
	}
}

// Ortho строит ортографическую проекцию Vulkan
func Ortho(left, right, bottom, top, near, far float32) Mat4 {
	rl := 1.0 / (right - left)
	tb := 1.0 / (top - bottom)
	nf := 1.0 / (near - far)

	return Mat4{
		2 * rl, 0, 0, 0,
		0, -2 * tb, 0, 0,
		0, 0, nf, 0,
		-(right + left) * rl, (top + bottom) * tb, near * nf, 1,
	}
}

// PerspectiveInfinite строит перспективу с бесконечной дальней плоскостью
func PerspectiveInfinite(fovYRadians, aspect, near float32) Mat4 {
	f := 1.0 / float32(math.Tan(float64(fovYRadians)/2))

	return Mat4{
		f / aspect, 0, 0, 0,
		0, -f, 0, 0,
		0, 0, -1, -near,
		0, 0, -1, 0,
	}
}
