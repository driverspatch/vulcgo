// SPDX-License-Identifier: MIT
//
// # Package postfx реализует hdr таргет, blur и tone mapping
//
// Типичный конвейер:
//
//	p := postfx.New(dev, w, h)
//	defer p.Close()
//	r.DrawToTarget(g, p.HDR(), objs) // сцена рисуется в HDR-таргет
//	p.Apply(g)                      // блюм + tone-map в swapchain
package postfx
