// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример загрузки KTX2-текстур двух форматов Basis Universal:
// eTC1S (BasisLZ, scheme 1) и UASTC (ZSTD, scheme 2). Обе декодируются в
// rGBA8 на CPU и рисуются на квадратах рядом. Mip-цепочка (если есть в
// файле) загружается из KTX2; для файлов без mip-ов цепочка генерится блитом

package main

import (
	"log"
	"path/filepath"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/render3d"
	"github.com/org-fe/vulcgo/vmath"
)

func main() {
	dev, err := gpu.New(gpu.Config{Width: 900, Height: 700, Title: "vulcgo ktx2", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	loader := gpu.NewLoader(dev, 4)
	var etc1sTex, uastcTex *gpu.Texture
	gpu.LoadKTX2Async(loader, dev, "kodim17_etc1s.ktx2", 0)
	gpu.LoadKTX2Async(loader, dev, "color_grid_uastc.ktx2", 0)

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
				log.Printf("texture %s ready", filepath.Base(name))
				switch filepath.Base(name) {
				case "kodim17_etc1s.ktx2":
					etc1sTex = v
				case "color_grid_uastc.ktx2":
					uastcTex = v
				}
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
		// два квада рядом: слева ETC1S, справа UASTC
		if etc1sTex != nil && uastcTex != nil {
			left := model.Scale(vmath.V3(0.45, 0.9, 1)).Translate(vmath.V3(-0.5, 0, 0))
			right := model.Scale(vmath.V3(0.45, 0.9, 1)).Translate(vmath.V3(0.5, 0, 0))
			objs := []render3d.Object{
				{Mesh: quad, Model: left, Color: vmath.V4(1, 1, 1, 1), Texture: etc1sTex},
				{Mesh: quad, Model: right, Color: vmath.V4(1, 1, 1, 1), Texture: uastcTex},
			}
			if err := r.DrawGraph(g, objs); err != nil {
				log.Fatalf("draw: %v", err)
			}
		}
		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
	if etc1sTex != nil {
		etc1sTex.Destroy()
	}
	if uastcTex != nil {
		uastcTex.Destroy()
	}
}
