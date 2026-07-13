// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// main.go - пример HDR bloom + shadow mapping через postfx. Сцена рендерится
// в HDR target (RGBA16F) с тенями, затем postfx делает bright-pass, blur и
// ACES tone mapping в swapchain

package main

import (
	"log"
	"math"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
	"github.com/org-fe/vulcgo/postfx"
	"github.com/org-fe/vulcgo/render3d"
	"github.com/org-fe/vulcgo/vmath"

	"github.com/org-fe/vulcgo/examples/internal/examplesutil"
)

func main() {
	dev, err := gpu.New(gpu.Config{Width: 1024, Height: 768, Title: "vulcgo postfx", VSync: true, MSAA: 4})
	if err != nil {
		log.Fatalf("create: %v", err)
	}
	defer dev.Close()

	r, err := render3d.New(dev)
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	defer r.Close()
	if err := r.EnableShadows(2048, 2048); err != nil {
		log.Fatalf("shadows: %v", err)
	}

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

	w, h := dev.FramebufferSize()
	fx, err := postfx.New(dev, uint32(w), uint32(h))
	if err != nil {
		log.Fatalf("postfx: %v", err)
	}
	defer fx.Close()

	lightDir := vmath.V3(0.4, -1.0, 0.6)
	lightVP := vmath.Ortho(-8, 8, -8, 8, -20, 20).Mul(
		vmath.LookAt(lightDir.Mul(-10), vmath.V3(0, 0, 0), vmath.V3(0, 1, 0)))
	dev.SetClear(0.08, 0.09, 0.11, 1.0)

	var angle float64
	for !dev.ShouldClose() {
		dev.Poll()
		fw, fh := dev.FramebufferSize()
		var aspect float32 = 1
		if fh > 0 {
			aspect = float32(fw) / float32(fh)
		}
		proj := vmath.Perspective(float32(math.Pi/4), aspect, 0.1, 100)
		view := vmath.LookAt(vmath.V3(3, 2, 4), vmath.V3(0, 0, 0), vmath.V3(0, 1, 0))
		r.SetCamera(proj.Mul(view))
		r.SetLight(lightDir, vmath.V3(1.2, 1.1, 0.9), vmath.V3(0.2, 0.2, 0.25), lightVP)
		if err := r.UpdateScene(); err != nil {
			log.Fatalf("scene: %v", err)
		}

		model := vmath.Identity().RotateY(float32(angle)).RotateX(float32(angle * 0.5))
		angle += 0.01

		g, err := graph.New(dev)
		if err != nil {
			log.Fatalf("begin: %v", err)
		}
		hdr := fx.HDR()
		if err := r.DrawToTarget(g, hdr, []render3d.Object{{
			Mesh:  mesh,
			Model: model,
			Color: vmath.V4(1.4, 0.7, 0.3, 1), // ярче 1.0, даёт bloom
		}}); err != nil {
			log.Fatalf("draw: %v", err)
		}
		if err := fx.Apply(g); err != nil {
			log.Fatalf("postfx: %v", err)
		}
		if err := g.End(); err != nil {
			log.Fatalf("end: %v", err)
		}
	}
}
