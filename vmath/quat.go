// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// quat.go - кватернионы вращения

package vmath

import "math"

// Quat кватернион (x, y, z - векторная часть, w - скалярная)
type Quat struct {
	X, Y, Z, W float32
}

// QuatIdentity единичный кватернион (без вращения)
func QuatIdentity() Quat { return Quat{W: 1} }

// FromAxisAngle строит кватернион вращения вокруг нормированной оси
func FromAxisAngle(axis Vec3, rad float32) Quat {
	a := axis.Normalize()
	s := float32(math.Sin(float64(rad) / 2))
	return Quat{a.X * s, a.Y * s, a.Z * s, float32(math.Cos(float64(rad) / 2))}
}

// FromEuler строит кватернион из углов Эйлера (pitch X, yaw Y, roll Z)
func FromEuler(pitch, yaw, roll float32) Quat {
	cp := float32(math.Cos(float64(pitch) / 2))
	sp := float32(math.Sin(float64(pitch) / 2))
	cy := float32(math.Cos(float64(yaw) / 2))
	sy := float32(math.Sin(float64(yaw) / 2))
	cr := float32(math.Cos(float64(roll) / 2))
	sr := float32(math.Sin(float64(roll) / 2))

	return Quat{
		W: cr*cp*cy + sr*sp*sy,
		X: sr*cp*cy - cr*sp*sy,
		Y: cr*sp*cy + sr*cp*sy,
		Z: cr*cp*sy - sr*sp*cy,
	}
}

func (q Quat) Length() float32 {
	return float32(math.Sqrt(float64(q.X*q.X + q.Y*q.Y + q.Z*q.Z + q.W*q.W)))
}

func (q Quat) Dot(b Quat) float32 { return q.X*b.X + q.Y*b.Y + q.Z*b.Z + q.W*b.W }

func (q Quat) Normalize() Quat {
	l := q.Length()
	if l > 0 {
		return Quat{q.X / l, q.Y / l, q.Z / l, q.W / l}
	}
	return q
}

// Conjugate сопряжённый кватернион
func (q Quat) Conjugate() Quat { return Quat{-q.X, -q.Y, -q.Z, q.W} }

// Equal сравнение с эпсилон (с учётом двойственности q и -q)
func (q Quat) Equal(b Quat) bool {
	if ApproxEqual(q.X, b.X) && ApproxEqual(q.Y, b.Y) && ApproxEqual(q.Z, b.Z) && ApproxEqual(q.W, b.W) {
		return true
	}
	return ApproxEqual(q.X, -b.X) && ApproxEqual(q.Y, -b.Y) && ApproxEqual(q.Z, -b.Z) && ApproxEqual(q.W, -b.W)
}

// Mul умножение кватернионов (q * r), применяет r затем q
func (q Quat) Mul(r Quat) Quat {
	return Quat{
		W: q.W*r.W - q.X*r.X - q.Y*r.Y - q.Z*r.Z,
		X: q.W*r.X + q.X*r.W + q.Y*r.Z - q.Z*r.Y,
		Y: q.W*r.Y - q.X*r.Z + q.Y*r.W + q.Z*r.X,
		Z: q.W*r.Z + q.X*r.Y - q.Y*r.X + q.Z*r.W,
	}
}

// RotateVec3 вращает вектор кватернионом: q * v * q^-1
func (q Quat) RotateVec3(v Vec3) Vec3 {
	qv := Quat{v.X, v.Y, v.Z, 0}
	res := q.Mul(qv).Mul(q.Conjugate())
	return Vec3{res.X, res.Y, res.Z}
}

// Slerp сферическая линейная интерполяция
func (q Quat) Slerp(r Quat, t float32) Quat {
	dot := q.Dot(r)

	// если угол тупой, берём короткий путь
	qr := r
	if dot < 0 {
		qr = Quat{-r.X, -r.Y, -r.Z, -r.W}
		dot = -dot
	}

	if dot > 1-Epsilon {
		// почти параллельны, линейная интерполяция
		return Quat{
			Lerp(q.X, qr.X, t),
			Lerp(q.Y, qr.Y, t),
			Lerp(q.Z, qr.Z, t),
			Lerp(q.W, qr.W, t),
		}.Normalize()
	}

	theta0 := float32(math.Acos(float64(dot)))
	theta := theta0 * t
	sinTheta := float32(math.Sin(float64(theta)))
	sinTheta0 := float32(math.Sin(float64(theta0)))

	s0 := float32(math.Cos(float64(theta))) - dot*sinTheta/sinTheta0
	s1 := sinTheta / sinTheta0

	return Quat{
		s0*q.X + s1*qr.X,
		s0*q.Y + s1*qr.Y,
		s0*q.Z + s1*qr.Z,
		s0*q.W + s1*qr.W,
	}
}

// ToMat4 переводит кватернион в матрицу вращения 4x4 (column-major)
func (q Quat) ToMat4() Mat4 {
	x, y, z, w := q.X, q.Y, q.Z, q.W
	xx, yy, zz := x*x, y*y, z*z
	xy, xz, yz := x*y, x*z, y*z
	wx, wy, wz := w*x, w*y, w*z

	return Mat4{
		1 - 2*(yy+zz), 2 * (xy + wz), 2 * (xz - wy), 0,
		2 * (xy - wz), 1 - 2*(xx+zz), 2 * (yz + wx), 0,
		2 * (xz + wy), 2 * (yz - wx), 1 - 2*(xx+yy), 0,
		0, 0, 0, 1,
	}
}

// FromQuat строит матрицу вращения из кватерниона
func FromQuat(q Quat) Mat4 { return q.ToMat4() }
