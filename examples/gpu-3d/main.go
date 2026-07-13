// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример 3D: вращающийся куб с lambert-освещением

package main

import (
	"log"
	"math"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/render3d"
	"github.com/org-fe/vulcgo/vmath"

	"github.com/org-fe/vulcgo/examples/internal/examplesutil"
)

func main() {
	dev, err := gpu.New(gpu.Config{Width: 1024, Height: 768, Title: "vulcgo 3d cube", VSync: true, MSAA: 4})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	r, err := render3d.New(dev)
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	defer r.Close()

	verts, idx16 := examplesutil.Cube()
	idxBytes := make([]byte, len(idx16)*2)
	for i, v := range idx16 {
		idxBytes[i*2] = byte(v)
		idxBytes[i*2+1] = byte(v >> 8)
	}
	mesh, err := render3d.NewMesh(dev, verts, idxBytes, uint32(len(idx16)), false)
	if err != nil {
		log.Fatalf("mesh: %v", err)
	}
	defer mesh.Destroy()

	dev.SetClear(0.08, 0.09, 0.11, 1.0)

	if err := r.EnableShadows(2048, 2048); err != nil {
		log.Fatalf("shadows: %v", err)
	}

	lightDir := vmath.V3(0.4, -1.0, 0.6)
	lightVP := vmath.Ortho(-8, 8, -8, 8, -20, 20).Mul(
		vmath.LookAt(lightDir.Mul(-10), vmath.V3(0, 0, 0), vmath.V3(0, 1, 0)))

	var angle float64
	for !dev.ShouldClose() {
		dev.Poll()
		w, h := dev.FramebufferSize()
		var aspect float32 = 1
		if h > 0 {
			aspect = float32(w) / float32(h)
		}
		proj := vmath.Perspective(float32(math.Pi/4), aspect, 0.1, 100)
		view := vmath.LookAt(vmath.V3(3, 2, 4), vmath.V3(0, 0, 0), vmath.V3(0, 1, 0))
		vp := proj.Mul(view)
		r.SetCamera(vp)
		r.SetLight(lightDir, vmath.V3(1, 0.95, 0.9), vmath.V3(0.25, 0.25, 0.3), lightVP)

		if err := r.UpdateScene(); err != nil {
			log.Fatalf("scene: %v", err)
		}

		model := vmath.Identity().RotateY(float32(angle)).RotateX(float32(angle * 0.5))
		angle += 0.01

		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		err = r.DrawGraph(g, []render3d.Object{{
			Mesh:  mesh,
			Model: model,
			Color: vmath.V4(0.9, 0.5, 0.2, 1),
		}})
		if err != nil {
			log.Fatalf("draw: %v", err)
		}
		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
}
