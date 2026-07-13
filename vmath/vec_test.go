// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// vec_test.go - тесты векторов

package vmath

import (
	"testing"
)

func TestVec2Ops(t *testing.T) {
	a := V2(1, 2)
	b := V2(3, 4)

	if got := a.Add(b); !got.Equal(V2(4, 6)) {
		t.Errorf("Add = %v, want {4 6}", got)
	}
	if got := b.Sub(a); !got.Equal(V2(2, 2)) {
		t.Errorf("Sub = %v, want {2 2}", got)
	}
	if got := a.Mul(2); !got.Equal(V2(2, 4)) {
		t.Errorf("Mul = %v, want {2 4}", got)
	}
	if got := b.Div(2); !got.Equal(V2(1.5, 2)) {
		t.Errorf("Div = %v, want {1.5 2}", got)
	}
	if got := a.Dot(b); got != 11 {
		t.Errorf("Dot = %v, want 11", got)
	}
	if got := a.Negate(); !got.Equal(V2(-1, -2)) {
		t.Errorf("Negate = %v, want {-1 -2}", got)
	}
	if got := a.LengthSq(); got != 5 {
		t.Errorf("LengthSq = %v, want 5", got)
	}
}

func TestVec3Ops(t *testing.T) {
	a := V3(1, 0, 0)
	b := V3(0, 1, 0)

	if got := a.Cross(b); !got.Equal(V3(0, 0, 1)) {
		t.Errorf("Cross = %v, want {0 0 1}", got)
	}
	if got := b.Cross(a); !got.Equal(V3(0, 0, -1)) {
		t.Errorf("Cross = %v, want {0 0 -1}", got)
	}
	if got := a.Dot(b); got != 0 {
		t.Errorf("Dot = %v, want 0", got)
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		v    Vec3
		want float32
	}{
		{"unit", V3(1, 0, 0), 1},
		{"scaled", V3(0, 3, 0), 1},
		{"diag", V3(1, 1, 1), 1},
		{"zero", V3(0, 0, 0), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n := tc.v.Normalize()
			got := n.Length()
			if Abs(got-tc.want) > Epsilon {
				t.Errorf("Normalize().Length() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestVec4FromVec3(t *testing.T) {
	v := V3(1, 2, 3).Vec4(1)
	if !v.Equal(V4(1, 2, 3, 1)) {
		t.Errorf("Vec4 = %v, want {1 2 3 1}", v)
	}
	if !v.XYZ().Equal(V3(1, 2, 3)) {
		t.Errorf("XYZ = %v, want {1 2 3}", v.XYZ())
	}
}

func TestLerp(t *testing.T) {
	if got := V3(0, 0, 0).Lerp(V3(10, 20, 30), 0.5); !got.Equal(V3(5, 10, 15)) {
		t.Errorf("Lerp = %v, want {5 10 15}", got)
	}
	if got := V2(0, 0).Lerp(V2(2, 4), 0.25); !got.Equal(V2(0.5, 1)) {
		t.Errorf("Lerp = %v, want {0.5 1}", got)
	}
}

func BenchmarkVec3Normalize(b *testing.B) {
	v := V3(3, 1, 2)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v = v.Normalize()
	}
}
