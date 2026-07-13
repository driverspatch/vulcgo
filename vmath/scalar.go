// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// scalar.go - скалярные и угловые утилиты

package vmath

import "math"

const (
	Pi      = float32(math.Pi)
	TwoPi   = float32(2 * math.Pi)
	HalfPi  = float32(math.Pi / 2)
	Epsilon = 1e-6
)

func Radians(deg float32) float32 { return deg * Pi / 180 }

func Degrees(rad float32) float32 { return rad * 180 / Pi }

func Clamp(x, lo, hi float32) float32 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func Lerp(a, b, t float32) float32 { return a + (b-a)*t }

func Min(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func Max(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func Abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// ApproxEqual сравнивает два float32 с учётом эпсилон
func ApproxEqual(a, b float32) bool { return Abs(a-b) <= Epsilon }
