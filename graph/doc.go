// SPDX-License-Identifier: MIT
//
// package graph - высокоуровневый билдер командного графа кадра
// Скрывает устройство и swapchain: Begin/Pass*/End вместо ручного
// dev.Begin/Frame.End
//
//	g, _ := graph.New(dev)
//	g.PassRender(func(e *gpu.Encoder) { e.Draw(3, 1, 0, 0) })
//	g.End()
package graph
