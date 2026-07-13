// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// text.go - растровый текст в 2d рендерере
// использует встроенный фиксированный шрифт basicfont
// строка растеризуется в rgba и рисуется одним спрайтом
// без внешних ассетов

package render2d

import (
	"image"
	"image/color"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/verr"
)

// drawTextImage растеризует s белым на прозрачном фоне
func drawTextImage(s string, f font.Face) *image.RGBA {
	dr, _ := font.BoundString(f, s)
	w := dr.Max.X.Ceil() - dr.Min.X.Floor()
	h := dr.Max.Y.Ceil() - dr.Min.Y.Floor()
	if w <= 0 || h <= 0 {
		w, h = 1, 1
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(color.White),
		Face: f,
		Dot:  fixed.Point26_6{X: -dr.Min.X, Y: -dr.Min.Y},
	}
	d.DrawString(s)
	return img
}

// drawText рисует строку отдельным draw с собственной текстурой
// батч использует одну текстуру на вызов. возвращает ширину в мировых единицах
// scale задаёт высоту строки в пикселях
// для статичного текста кэшируй DrawTextTexture и рисуй через DrawSprite
func (r *Renderer) DrawText(f *gpu.Frame, s string, x, y, scale float32, c color.RGBA) float32 {
	tex, w, h, err := r.DrawTextTexture(s)
	if err != nil {
		return 0
	}
	r.frameTextures = append(r.frameTextures, tex)
	r.Begin()
	r.DrawSprite(Sprite{
		X: x, Y: y,
		W: float32(w) * scale / float32(h),
		H: scale,
		R: float32(c.R) / 255, G: float32(c.G) / 255, B: float32(c.B) / 255, A: float32(c.A) / 255,
		U0: 0, V0: 0, U1: 1, V1: 1,
	})
	if err := r.Draw(f, tex); err != nil {
		return 0
	}
	return float32(w) * scale / float32(h)
}

// drawTextTexture растеризует строку в gpu текстуру
// текстуру освобождает вызывающий
// возвращает размеры в пикселях
func (r *Renderer) DrawTextTexture(s string) (*gpu.Texture, int, int, error) {
	img := drawTextImage(s, basicfont.Face7x13)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pixels := img.Pix
	tex, err := r.dev.NewTexture(uint32(w), uint32(h), gpu.FormatRGBA8Unorm, 1)
	if err != nil {
		return nil, 0, 0, verr.Wrap(verr.CodeResource, "r2d text texture", err)
	}
	if err := tex.Upload(pixels); err != nil {
		tex.Destroy()
		return nil, 0, 0, err
	}
	return tex, w, h, nil
}
