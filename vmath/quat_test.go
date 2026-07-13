// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// quat_test.go - тесты кватернионов

package vmath

import (
	"testing"
)

func TestQuatIdentityRotation(t *testing.T) {
	q := QuatIdentity()
	v := V3(1, 2, 3)
	if got := q.RotateVec3(v); !got.Equal(v) {
		t.Errorf("identity rotation = %v, want %v", got, v)
	}
}

func TestQuatRotationMatchesMatrix(t *testing.T) {
	axis := V3(1, 2, 3)
	rad := float32(0.9)
	q := FromAxisAngle(axis, rad)
	m := Rotation(axis, rad)

	v := V3(5, -2, 1)
	qv := q.RotateVec3(v)
	mv := m.MulVec4(v.Vec4(0)).XYZ()

	if !qv.Equal(mv) {
		t.Errorf("quat rotation %v != matrix rotation %v", qv, mv)
	}
}

func TestQuatFromEuler(t *testing.T) {
	// чистое вращение вокруг Y на pi
	q := FromEuler(0, Pi, 0)
	qv := q.RotateVec3(V3(1, 0, 0))
	if !qv.Equal(V3(-1, 0, 0)) {
		t.Errorf("euler yaw pi: %v, want {-1 0 0}", qv)
	}
}

func TestQuatMul(t *testing.T) {
	qx := FromAxisAngle(V3(1, 0, 0), HalfPi)
	qy := FromAxisAngle(V3(0, 1, 0), HalfPi)
	combined := qy.Mul(qx)

	v := V3(1, 0, 0)
	got := combined.RotateVec3(v)
	// сначала X на 90° (1,0,0)->(1,0,0), затем Y на 90° (1,0,0)->(0,0,-1)
	want := V3(0, 0, -1)
	if !got.Equal(want) {
		t.Errorf("qx then qy: %v, want %v", got, want)
	}
}

func TestSlerpEndpoints(t *testing.T) {
	a := FromAxisAngle(V3(0, 1, 0), 0)
	b := FromAxisAngle(V3(0, 1, 0), 1.0)

	if got := a.Slerp(b, 0); !got.Normalize().Equal(a.Normalize()) {
		t.Errorf("Slerp(a,b,0) = %v, want %v", got, a)
	}
	if got := a.Slerp(b, 1); !got.Normalize().Equal(b.Normalize()) {
		t.Errorf("Slerp(a,b,1) = %v, want %v", got, b)
	}
}

func TestSlerpMidpoint(t *testing.T) {
	a := FromAxisAngle(V3(0, 1, 0), 0)
	b := FromAxisAngle(V3(0, 1, 0), Pi)
	mid := a.Slerp(b, 0.5)
	if !ApproxEqual(mid.W, float32(0.70710678)) {
		t.Errorf("Slerp midpoint W = %v, want ~0.7071", mid.W)
	}
}

func TestQuatToMat4MatchesRotation(t *testing.T) {
	q := FromAxisAngle(V3(0, 0, 1), 0.6)
	mq := q.ToMat4()
	mr := RotationZ(0.6)
	if !matEqual(mq, mr) {
		t.Errorf("ToMat4 = %v, RotationZ = %v", mq, mr)
	}
}

func BenchmarkQuatSlerp(b *testing.B) {
	a := FromAxisAngle(V3(0, 1, 0), 0.2)
	c := FromAxisAngle(V3(0, 1, 0), 1.5)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a = a.Slerp(c, 0.5)
	}
}
