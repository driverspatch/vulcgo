// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// transform.go - трансформация объекта

package vmath

// Transform хранит позицию, вращение и масштаб
type Transform struct {
	Position Vec3
	Rotation Quat
	Scale    Vec3
}

func NewTransform() Transform {
	return Transform{
		Position: Vec3{0, 0, 0},
		Rotation: QuatIdentity(),
		Scale:    Vec3{1, 1, 1},
	}
}

// Matrix собирает итоговую матрицу модели
func (t Transform) Matrix() Mat4 {
	return Compose(t.Position, t.Rotation, t.Scale)
}

func (t *Transform) Translate(d Vec3) { t.Position = t.Position.Add(d) }

func (t *Transform) SetScale(s Vec3) { t.Scale = s }

// Rotate добавляет вращение кватернионом
func (t *Transform) Rotate(q Quat) { t.Rotation = q.Mul(t.Rotation).Normalize() }

// Forward вектор "вперёд" (куда смотрит объект), -Z в локальном пространстве
func (t Transform) Forward() Vec3 { return t.Rotation.RotateVec3(Vec3{0, 0, -1}) }

// Right вектор "вправо", +X в локальном пространстве
func (t Transform) Right() Vec3 { return t.Rotation.RotateVec3(Vec3{1, 0, 0}) }

// Up вектор "вверх", +Y в локальном пространстве
func (t Transform) Up() Vec3 { return t.Rotation.RotateVec3(Vec3{0, 1, 0}) }
