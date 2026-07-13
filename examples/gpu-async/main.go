// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример асинхронной загрузки геометрии (OBJ) через gpu.Loader
// Тяжёлый парсинг идёт в горутине, GPU-загрузка буфера в основном потоке
// по готовности, поэтому кадр не блокируется

package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/render3d"
	"github.com/org-fe/vulcgo/vmath"
)

const sampleOBJ = `
v -1 -1 0
v 1 -1 0
v 1 1 0
v -1 1 0
vn 0 0 1
vt 0 0
vt 1 0
vt 1 1
vt 0 1
f 1/1/1 2/2/1 3/3/1 4/4/1
`

func main() {
	dev, err := gpu.New(gpu.Config{Width: 800, Height: 600, Title: "vulcgo async", VSync: true})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	// пишем OBJ во временный файл и грузим асинхронно
	tmp := filepath.Join(os.TempDir(), "vulcgo_sample.obj")
	if err := os.WriteFile(tmp, []byte(sampleOBJ), 0o644); err != nil {
		log.Fatalf("write: %v", err)
	}
	defer os.Remove(tmp)

	loader := gpu.NewLoader(dev, 4)
	render3d.LoadOBJAsync(loader, dev, tmp)

	// имитируем кадры, пока грузится
	var mesh *render3d.Mesh
	r, err := render3d.New(dev)
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	defer r.Close()
	for !dev.ShouldClose() {
		dev.Poll()
		if mesh == nil {
			for {
				name, val, lerr, ok := loader.Poll()
				if !ok {
					break
				}
				if lerr != nil {
					log.Fatalf("load %s: %v", name, lerr)
				}
				if v, ok := val.(*render3d.Mesh); ok {
					mesh = v
					log.Printf("mesh %s ready: %d indices", name, v.Indices())
				}
			}
		}
		f, err := dev.Begin()
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		if mesh != nil {
			objs := []render3d.Object{{
				Mesh:  mesh,
				Model: vmath.Identity(),
				Color: vmath.Vec4{X: 1, Y: 1, Z: 1, W: 1},
			}}
			if err := r.Draw(f, objs); err != nil {
				log.Fatalf("draw: %v", err)
			}
		}
		if err := f.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
	if mesh != nil {
		mesh.Destroy()
	}
}
