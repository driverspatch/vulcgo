// SPDX-License-Identifier: MIT
//
// # Package render2d предоставляет 2d рендерер для спрайтов и текстур
//
// Типичный цикл:
//
//	r, _ := render2d.New(dev)
//	defer r.Close()
//	for !dev.ShouldClose() {
//		dev.Poll()
//		f, _ := dev.Begin()
//		r.Begin()
//		r.DrawSprite(render2d.Sprite{X: x, Y: y, W: w, H: h})
//		r.End()
//		f.End()
//	}
package render2d
