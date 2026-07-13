// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример 2D batch renderer: рисуем 1000 спрайтов одним draw call

package main

import (
	"fmt"
	"image/color"
	"log"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/render2d"
	"github.com/org-fe/vulcgo/vmath"
)

func main() {
	dev, err := gpu.New(gpu.Config{Width: 1024, Height: 768, Title: "vulcgo 2d batch", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	white, err := dev.NewTexture(1, 1, gpu.FormatRGBA8Srgb, 1)
	if err != nil {
		log.Fatalf("tex: %v", err)
	}
	defer white.Destroy()
	if err := white.Upload([]byte{0xff, 0xff, 0xff, 0xff}); err != nil {
		log.Fatalf("upload: %v", err)
	}

	r, err := render2d.New(dev)
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	defer r.Close()

	// ортографическая проекция: мировые координаты [0,w]x[0,h]
	proj := vmath.Ortho(0, 1024, 0, 768, 0, 1)
	r.SetProjection(proj)

	dev.SetClear(0.08, 0.09, 0.11, 1.0)

	for !dev.ShouldClose() {
		dev.Poll()
		if dev.KeyDown(gpu.KeyEscape) {
			break
		}
		mx, my := dev.MousePos()
		r.Begin()
		for i := 0; i < 1000; i++ {
			x := float32((i % 50) * 20)
			y := float32((i / 50) * 20)
			r.DrawSprite(render2d.Sprite{
				X: x, Y: y, W: 16, H: 16,
				R: 0.2 + 0.6*float32(i)/1000, G: 0.8, B: 0.3, A: 1,
				U0: 0, V0: 0, U1: 1, V1: 1,
			})
		}
		f, err := dev.Begin()
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		if err := r.Draw(f, white); err != nil {
			log.Fatalf("draw: %v", err)
		}
		// текст рисуется отдельным draw-вызовом с собственной текстурой
		r.DrawText(f, "vulcgo 2d batch, 1000 sprites", 20, 740, 24,
			color.RGBA{0xff, 0xff, 0xff, 0xff})
		r.DrawText(f, fmt.Sprintf("mouse %.0f,%.0f  [Esc exit]", mx, my), 20, 712, 18,
			color.RGBA{0x9a, 0xd0, 0xff, 0xff})
		if err := f.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
		r.End()
	}
}
