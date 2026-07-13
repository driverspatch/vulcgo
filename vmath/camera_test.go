// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// camera_test.go - тесты камеры и проекций под Vulkan

package vmath

import (
	"testing"
)

func TestLookAt(t *testing.T) {
	// камера в начале координат, смотрит в -Z, up = +Y
	view := LookAt(V3(0, 0, 0), V3(0, 0, -1), V3(0, 1, 0))
	if !matEqual(view, Identity()) {
		t.Errorf("LookAt origin/-Z should be Identity, got %v", view)
	}

	// камера сдвинута на +5 по Z. точка (0,0,0) в видовых координатах -> (0,0,-5)
	view = LookAt(V3(0, 0, 5), V3(0, 0, -1), V3(0, 1, 0))
	q := view.MulVec4(V4(0, 0, 0, 1))
	if !q.Equal(V4(0, 0, -5, 1)) {
		t.Errorf("LookAt translated point = %v, want {0 0 -5 1}", q)
	}
}

func TestPerspectiveVulkan(t *testing.T) {
	fov := Radians(90)
	aspect := float32(1)
	near, far := float32(0.1), float32(100)
	p := Perspective(fov, aspect, near, far)

	// column-major: m[5] должен быть отрицательным из-за Y-flip Vulkan
	if p[5] >= 0 {
		t.Errorf("Vulkan Y-flip: m[5] = %v, want < 0", p[5])
	}
	// глубина zero-to-one: типичная форма perspective vulkan даёт m[10] и m[14] > 0 по модулю
	if p[11] != -1 {
		t.Errorf("perspective m[11] = %v, want -1", p[11])
	}

	// точка на near-плоскости по оси Z (0,0,-0.1) -> ndc.z должен быть 0
	clip := p.MulVec4(V4(0, 0, -near, 1))
	if !ApproxEqual(clip.Z/clip.W, 0) {
		t.Errorf("near plane ndc.z = %v, want 0", clip.Z/clip.W)
	}
	// точка на far-плоскости -> ndc.z должен быть 1
	clip = p.MulVec4(V4(0, 0, -far, 1))
	ndcZ := clip.Z / clip.W
	if !ApproxEqual(ndcZ, 1) {
		t.Errorf("far plane ndc.z = %v, want 1", ndcZ)
	}
}

func TestOrthoVulkan(t *testing.T) {
	o := Ortho(-1, 1, -1, 1, 0.1, 100)
	// y-flip: m[5] = -2/tb < 0
	if o[5] >= 0 {
		t.Errorf("Vulkan Ortho Y-flip: m[5] = %v, want < 0", o[5])
	}
	// центр ближней плоскости -> ndc.z = 0
	clip := o.MulVec4(V4(0, 0, -0.1, 1))
	if !ApproxEqual(clip.Z/clip.W, 0) {
		t.Errorf("near plane ndc.z = %v, want 0", clip.Z/clip.W)
	}
	// центр дальней плоскости -> ndc.z = 1
	clip = o.MulVec4(V4(0, 0, -100, 1))
	if !ApproxEqual(clip.Z/clip.W, 1) {
		t.Errorf("far plane ndc.z = %v, want 1", clip.Z/clip.W)
	}
	// угол экрана (1,1): x -> ndc.x=1, y инвертируется -> ndc.y=-1 (Vulkan Y-flip)
	clip = o.MulVec4(V4(1, 1, -1, 1))
	if !ApproxEqual(clip.X/clip.W, 1) || !ApproxEqual(clip.Y/clip.W, -1) {
		t.Errorf("corner ndc = %v %v, want 1 -1", clip.X/clip.W, clip.Y/clip.W)
	}
}

func TestPerspectiveInverseView(t *testing.T) {
	view := LookAt(V3(2, 3, 4), V3(0, 0, 0), V3(0, 1, 0))
	inv := view.Inverse()
	if !matEqual(view.Mul(inv), Identity()) {
		t.Errorf("LookAt * inverse != Identity")
	}
}
