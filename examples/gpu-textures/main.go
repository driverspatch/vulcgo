// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример асинхронной загрузки текстур (png) и glTF модели через
// gpu.Loader. Кадр не блокируется на декодирование/парсинг: готовые ресурсы
// подхватываются по мере поступления

package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/render3d"
	"github.com/org-fe/vulcgo/vmath"
)

func writeSamplePNG(path string) error {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 128, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func main() {
	dev, err := gpu.New(gpu.Config{Width: 900, Height: 700, Title: "vulcgo textures", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	// временный png
	pngPath := filepath.Join(os.TempDir(), "vulcgo_tex.png")
	if err := writeSamplePNG(pngPath); err != nil {
		log.Fatalf("png: %v", err)
	}
	defer os.Remove(pngPath)

	loader := gpu.NewLoader(dev, 4)
	var tex *gpu.Texture
	gpu.LoadTextureAsync(loader, dev, pngPath, 1)

	dev.SetClear(0.1, 0.1, 0.12, 1.0)

	quad, err := render3d.NewMesh(dev,
		[]float32{
			-1, -1, 0, 0, 0, 1, 0, 0,
			1, -1, 0, 0, 0, 1, 1, 0,
			1, 1, 0, 0, 0, 1, 1, 1,
			-1, 1, 0, 0, 0, 1, 0, 1,
		},
		[]byte{0, 1, 2, 0, 2, 3}, 6, false)
	if err != nil {
		log.Fatalf("mesh: %v", err)
	}
	defer quad.Destroy()
	r, err := render3d.New(dev)
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	defer r.Close()

	var angle float64
	for !dev.ShouldClose() {
		dev.Poll()
		// подхватываем готовые ресурсы
		for {
			name, val, lerr, ok := loader.Poll()
			if !ok {
				break
			}
			if lerr != nil {
				log.Printf("load %s: %v", name, lerr)
				continue
			}
			switch v := val.(type) {
			case *gpu.Texture:
				tex = v
				log.Printf("texture %s ready", name)
			}
		}

		w, h := dev.FramebufferSize()
		proj := vmath.Perspective(1.0, float32(w)/float32(h), 0.1, 100)
		view := vmath.LookAt(vmath.V3(0, 0, 4), vmath.V3(0, 0, 0), vmath.V3(0, 1, 0))
		r.SetCamera(proj.Mul(view))
		if err := r.UpdateScene(); err != nil {
			log.Fatalf("scene: %v", err)
		}
		model := vmath.Identity().RotateY(float32(angle)).RotateX(float32(angle * 0.5))
		angle += 0.01

		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		// ещё грузимся, пустой кадр
		if tex != nil {
			err = r.DrawGraph(g, []render3d.Object{{
				Mesh:    quad,
				Model:   model,
				Color:   vmath.V4(1, 1, 1, 1),
				Texture: tex,
			}})
			if err != nil {
				log.Fatalf("draw: %v", err)
			}
		}
		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
	if tex != nil {
		tex.Destroy()
	}
}
