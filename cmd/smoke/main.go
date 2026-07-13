// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://github.com/org-fe/vulcgo
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - smoke тест cpu и gpu путей

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/gpu/astc"
	"github.com/org-fe/vulcgo/gpu/etc1s"
	"github.com/org-fe/vulcgo/vmath"
)

func main() {
	var fails int
	check := func(name string, err error) {
		if err != nil {
			fmt.Printf("  FAIL %-30s %v\n", name, err)
			fails++
			return
		}
		fmt.Printf("  ok   %-30s\n", name)
	}

	fmt.Println("== vmath ==")
	{
		a := vmath.V3(1, 2, 3)
		b := vmath.V3(4, 5, 6)
		if got := a.Add(b); !got.Equal(vmath.V3(5, 7, 9)) {
			check("Vec3.Add", fmt.Errorf("got %v", got))
		} else {
			check("Vec3.Add", nil)
		}
		if got := a.Cross(b); !got.Equal(vmath.V3(-3, 6, -3)) {
			check("Vec3.Cross", fmt.Errorf("got %v", got))
		} else {
			check("Vec3.Cross", nil)
		}
		n := vmath.V3(0, 3, 4).Normalize()
		if d := n.Length(); d < 0.999 || d > 1.001 {
			check("Vec3.Normalize", fmt.Errorf("len %v", d))
		} else {
			check("Vec3.Normalize", nil)
		}
		q := vmath.QuatIdentity()
		r := q.RotateVec3(vmath.V3(1, 0, 0))
		if !r.Equal(vmath.V3(1, 0, 0)) {
			check("Quat.RotateVec3", fmt.Errorf("got %v", r))
		} else {
			check("Quat.RotateVec3", nil)
		}
		m := vmath.Translation(vmath.V3(1, 2, 3))
		p := m.MulVec4(vmath.V4(0, 0, 0, 1))
		if !p.Equal(vmath.V4(1, 2, 3, 1)) {
			check("Mat4.Translation", fmt.Errorf("got %v", p))
		} else {
			check("Mat4.Translation", nil)
		}
	}

	fmt.Println("== astc (UASTC roundtrip) ==")
	{
		blk := astc.PackSolid4x4(10, 20, 30, 255)
		out := make([]byte, 64)
		if err := astc.Decode4x4(blk, out); err != nil {
			check("astc.Decode4x4", err)
		} else {
			ok := true
			for i := 0; i < 16; i++ {
				px := out[i*4:]
				if px[0] != 10 || px[1] != 20 || px[2] != 30 || px[3] != 255 {
					ok = false
					break
				}
			}
			if !ok {
				check("astc.Decode4x4", fmt.Errorf("pixel mismatch"))
			} else {
				check("astc.Decode4x4", nil)
			}
		}
	}

	fmt.Println("== etc1s (real KTX2 decode) ==")
	{
		path := filepath.Join("testdata", "kodim17_etc1s.ktx2")
		if _, err := os.Stat(path); err != nil {
			path = filepath.Join("..", "..", "testdata", "kodim17_etc1s.ktx2")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			check("etc1s sample read", err)
		} else {
			rgba, w, h, err := etc1s.Transcode(data)
			if err != nil {
				check("etc1s.Transcode", err)
			} else if w != 512 || h != 768 || len(rgba) != 512*768*4 {
				check("etc1s.Transcode", fmt.Errorf("size %dx%d len %d", w, h, len(rgba)))
			} else {
				var nz int
				for i := 0; i < len(rgba); i += 4 {
					if rgba[i] != 0 || rgba[i+1] != 0 || rgba[i+2] != 0 {
						nz++
					}
				}
				if nz == 0 {
					check("etc1s.Transcode", fmt.Errorf("all black"))
				} else {
					check("etc1s.Transcode", nil)
				}
			}
		}
	}

	fmt.Println("== gpu (device init on real hardware) ==")
	{
		dev, err := gpu.New(gpu.Config{Width: 64, Height: 64, Title: "smoke-gpu", VSync: false})
		if err != nil {
			check("gpu.New", err)
		} else {
			lim := dev.GetLimits()
			if lim.MaxPushConstantsSize == 0 {
				check("gpu.GetLimits", fmt.Errorf("zero limits"))
			} else {
				check("gpu.New + GetLimits", nil)
			}
			dev.Close()
		}
	}

	fmt.Println()
	if fails == 0 {
		fmt.Println("SMOKE OK: все пути работают")
	} else {
		fmt.Printf("SMOKE FAIL: %d проверок провалено\n", fails)
		os.Exit(1)
	}
}
