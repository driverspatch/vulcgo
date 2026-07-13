// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// mat_test.go - тесты матриц

package vmath

import (
	"testing"
)

func matEqual(a, b Mat4) bool {
	for i := 0; i < 16; i++ {
		if !ApproxEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func TestIdentityMul(t *testing.T) {
	m := Translation(V3(1, 2, 3)).Mul(RotationX(0.5)).Scale(V3(2, 2, 2))
	if got := Identity().Mul(m); !matEqual(got, m) {
		t.Errorf("Identity * M != M\n got=%v\nwant=%v", got, m)
	}
	if got := m.Mul(Identity()); !matEqual(got, m) {
		t.Errorf("M * Identity != M\n got=%v\nwant=%v", got, m)
	}
}

func TestInverse(t *testing.T) {
	tests := []Mat4{
		Translation(V3(1, -2, 3)),
		Scaling(V3(2, 3, 4)),
		RotationX(0.7),
		RotationY(-1.1),
		RotationZ(2.0),
		Translation(V3(1, 2, 3)).Mul(RotationY(0.6)).Scale(V3(2, 2, 2)),
	}
	for i, m := range tests {
		inv := m.Inverse()
		prod := m.Mul(inv)
		if !matEqual(prod, Identity()) {
			t.Errorf("case %d: M * M^-1 != Identity\n got=%v", i, prod)
		}
	}
}

func TestTranspose(t *testing.T) {
	m := Mat4{
		1, 2, 3, 4,
		5, 6, 7, 8,
		9, 10, 11, 12,
		13, 14, 15, 16,
	}
	tr := m.Transpose()
	want := Mat4{
		1, 5, 9, 13,
		2, 6, 10, 14,
		3, 7, 11, 15,
		4, 8, 12, 16,
	}
	if !matEqual(tr, want) {
		t.Errorf("Transpose = %v, want %v", tr, want)
	}
}

func TestDeterminant(t *testing.T) {
	if d := Identity().Determinant(); !ApproxEqual(d, 1) {
		t.Errorf("Identity det = %v, want 1", d)
	}
	// детерминант масштаба 2x2x2 = 8
	if d := Scaling(V3(2, 2, 2)).Determinant(); !ApproxEqual(d, 8) {
		t.Errorf("Scale(2) det = %v, want 8", d)
	}
	// вращение сохраняет объём
	if d := RotationZ(1.2).Determinant(); !ApproxEqual(d, 1) {
		t.Errorf("Rotation det = %v, want 1", d)
	}
}

func TestTranslationMatrix(t *testing.T) {
	m := Translation(V3(1, 2, 3))
	if !ApproxEqual(m[12], 1) || !ApproxEqual(m[13], 2) || !ApproxEqual(m[14], 3) {
		t.Errorf("Translation components wrong: %v %v %v", m[12], m[13], m[14])
	}
	// точка (0,0,0) смещается в (1,2,3)
	p := m.MulVec4(V4(0, 0, 0, 1))
	if !p.Equal(V4(1, 2, 3, 1)) {
		t.Errorf("translated point = %v, want {1 2 3 1}", p)
	}
}

func TestCompose(t *testing.T) {
	pos := V3(10, 0, 0)
	rot := FromAxisAngle(V3(0, 1, 0), HalfPi)
	scale := V3(2, 2, 2)
	m := Compose(pos, rot, scale)

	// вектор (1,0,0) масштабируется в 2, вращается на 90° вокруг Y -> (0,0,-2), плюс позиция
	p := m.MulVec4(V4(1, 0, 0, 1))
	want := V4(10, 0, -2, 1)
	if !p.Equal(want) {
		t.Errorf("Compose point = %v, want %v", p, want)
	}
}

func BenchmarkMat4Mul(b *testing.B) {
	a := Translation(V3(1, 2, 3)).Mul(RotationY(0.5))
	c := Scaling(V3(2, 2, 2))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a = a.Mul(c)
	}
}
