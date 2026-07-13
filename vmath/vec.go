// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// vec.go - векторы Vec2, Vec3, Vec4

package vmath

import "math"

// Vec2 двумерный вектор
type Vec2 struct {
	X, Y float32
}

// Vec3 трёхмерный вектор
type Vec3 struct {
	X, Y, Z float32
}

// Vec4 четырёхмерный вектор
type Vec4 struct {
	X, Y, Z, W float32
}

func V2(x, y float32) Vec2 { return Vec2{X: x, Y: y} }

func V3(x, y, z float32) Vec3 { return Vec3{X: x, Y: y, Z: z} }

func V4(x, y, z, w float32) Vec4 { return Vec4{X: x, Y: y, Z: z, W: w} }

func (a Vec2) Add(b Vec2) Vec2 { return Vec2{a.X + b.X, a.Y + b.Y} }

func (a Vec2) Sub(b Vec2) Vec2 { return Vec2{a.X - b.X, a.Y - b.Y} }

func (a Vec2) Mul(s float32) Vec2 { return Vec2{a.X * s, a.Y * s} }

func (a Vec2) Div(s float32) Vec2 { return Vec2{a.X / s, a.Y / s} }

func (a Vec2) Dot(b Vec2) float32 { return a.X*b.X + a.Y*b.Y }

func (a Vec2) Length() float32 { return float32(math.Sqrt(float64(a.X*a.X + a.Y*a.Y))) }

func (a Vec2) LengthSq() float32 { return a.X*a.X + a.Y*a.Y }

func (a Vec2) Normalize() Vec2 {
	l := a.Length()
	if l > 0 {
		return Vec2{a.X / l, a.Y / l}
	}
	return a
}

func (a Vec2) Negate() Vec2 { return Vec2{-a.X, -a.Y} }

func (a Vec2) Lerp(b Vec2, t float32) Vec2 {
	return Vec2{Lerp(a.X, b.X, t), Lerp(a.Y, b.Y, t)}
}

func (a Vec2) Equal(b Vec2) bool {
	return ApproxEqual(a.X, b.X) && ApproxEqual(a.Y, b.Y)
}

func (a Vec3) Add(b Vec3) Vec3 { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }

func (a Vec3) Sub(b Vec3) Vec3 { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }

func (a Vec3) Mul(s float32) Vec3 { return Vec3{a.X * s, a.Y * s, a.Z * s} }

func (a Vec3) Div(s float32) Vec3 { return Vec3{a.X / s, a.Y / s, a.Z / s} }

func (a Vec3) Dot(b Vec3) float32 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }

func (a Vec3) Length() float32 {
	return float32(math.Sqrt(float64(a.X*a.X + a.Y*a.Y + a.Z*a.Z)))
}

func (a Vec3) LengthSq() float32 { return a.X*a.X + a.Y*a.Y + a.Z*a.Z }

func (a Vec3) Normalize() Vec3 {
	l := a.Length()
	if l > 0 {
		return Vec3{a.X / l, a.Y / l, a.Z / l}
	}
	return a
}

func (a Vec3) Negate() Vec3 { return Vec3{-a.X, -a.Y, -a.Z} }

// Cross векторное произведение
func (a Vec3) Cross(b Vec3) Vec3 {
	return Vec3{
		a.Y*b.Z - a.Z*b.Y,
		a.Z*b.X - a.X*b.Z,
		a.X*b.Y - a.Y*b.X,
	}
}

func (a Vec3) Lerp(b Vec3, t float32) Vec3 {
	return Vec3{Lerp(a.X, b.X, t), Lerp(a.Y, b.Y, t), Lerp(a.Z, b.Z, t)}
}

func (a Vec3) Equal(b Vec3) bool {
	return ApproxEqual(a.X, b.X) && ApproxEqual(a.Y, b.Y) && ApproxEqual(a.Z, b.Z)
}

// XY возвращает первые две компоненты как Vec2
func (a Vec3) XY() Vec2 { return Vec2{a.X, a.Y} }

// XZ возвращает X и Z как Vec2
func (a Vec3) XZ() Vec2 { return Vec2{a.X, a.Z} }

// Vec4 дополняет вектор компонентой w
func (a Vec3) Vec4(w float32) Vec4 { return Vec4{a.X, a.Y, a.Z, w} }

func (a Vec4) Add(b Vec4) Vec4 { return Vec4{a.X + b.X, a.Y + b.Y, a.Z + b.Z, a.W + b.W} }

func (a Vec4) Sub(b Vec4) Vec4 { return Vec4{a.X - b.X, a.Y - b.Y, a.Z - b.Z, a.W - b.W} }

func (a Vec4) Mul(s float32) Vec4 { return Vec4{a.X * s, a.Y * s, a.Z * s, a.W * s} }

func (a Vec4) Div(s float32) Vec4 { return Vec4{a.X / s, a.Y / s, a.Z / s, a.W / s} }

func (a Vec4) Dot(b Vec4) float32 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z + a.W*b.W }

func (a Vec4) Length() float32 {
	return float32(math.Sqrt(float64(a.X*a.X + a.Y*a.Y + a.Z*a.Z + a.W*a.W)))
}

func (a Vec4) LengthSq() float32 { return a.X*a.X + a.Y*a.Y + a.Z*a.Z + a.W*a.W }

func (a Vec4) Normalize() Vec4 {
	l := a.Length()
	if l > 0 {
		return Vec4{a.X / l, a.Y / l, a.Z / l, a.W / l}
	}
	return a
}

func (a Vec4) Negate() Vec4 { return Vec4{-a.X, -a.Y, -a.Z, -a.W} }

func (a Vec4) Lerp(b Vec4, t float32) Vec4 {
	return Vec4{Lerp(a.X, b.X, t), Lerp(a.Y, b.Y, t), Lerp(a.Z, b.Z, t), Lerp(a.W, b.W, t)}
}

func (a Vec4) Equal(b Vec4) bool {
	return ApproxEqual(a.X, b.X) && ApproxEqual(a.Y, b.Y) && ApproxEqual(a.Z, b.Z) && ApproxEqual(a.W, b.W)
}

// XYZ возвращает первые три компоненты как Vec3
func (a Vec4) XYZ() Vec3 { return Vec3{a.X, a.Y, a.Z} }
