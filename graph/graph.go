// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// graph.go - простой граф pass для compute и render

package graph

import "github.com/org-fe/vulcgo/gpu"

// Graph управляет pass кадра
type Graph struct {
	dev *gpu.Device
	f   *gpu.Frame
	e   *gpu.Encoder
}

// New открывает кадр в ручном режиме
func New(dev *gpu.Device) (*Graph, error) {
	f, err := dev.BeginEx(false)
	if err != nil {
		return nil, err
	}
	return &Graph{dev: dev, f: f, e: f.Encoder()}, nil
}

// PassCompute запускает compute pass
func (g *Graph) PassCompute(cb func(e *gpu.Encoder)) {
	g.e.BeginCompute()
	cb(g.e)
}

// PassRender запускает render pass
func (g *Graph) PassRender(cb func(e *gpu.Encoder)) {
	g.e.BeginPass()
	cb(g.e)
	g.e.EndPass()
}

// PassRenderTarget запускает pass в offscreen таргете
func (g *Graph) PassRenderTarget(t *gpu.RenderTarget, cb func(e *gpu.Encoder)) {
	g.e.BeginTargetPass(t)
	cb(g.e)
	g.e.EndPass()
}

func (g *Graph) End() error {
	return g.f.End()
}

func (g *Graph) Frame() *gpu.Frame {
	return g.f
}
