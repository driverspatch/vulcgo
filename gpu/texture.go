// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// texture.go - загрузка png, jpeg, gif и webp

package gpu

import (
	"image"
	"image/draw"
	"io"
	"os"

	"github.com/org-fe/vulcgo/verr"
	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// LoadTexture декодирует изображение и загружает rgba8 текстуру
func LoadTexture(dev *Device, r io.Reader, mips int) (*Texture, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, verr.Wrap(verr.CodeParse, "decode image", err)
	}
	return uploadImage(dev, img, mips)
}

// LoadTextureFile загружает текстуру из файла
func LoadTextureFile(dev *Device, path string, mips int) (*Texture, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LoadTexture(dev, f, mips)
}

// LoadTextureAsync запускает асинхронную загрузку текстуру через loader
// декодирование (IO/CPU) идёт в горутине, GPU-загрузка в основном потоке
func LoadTextureAsync(loader *Loader, dev *Device, path string, mips int) {
	loader.Go(path, func() (LoadFunc, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		tex, err := LoadTexture(dev, f, mips)
		if err != nil {
			return nil, err
		}
		return func(_ *Device) (any, error) {
			return tex, nil
		}, nil
	})
}

// uploadImage конвертирует image.Image в RGBA8 и грузит в текстуру
func uploadImage(dev *Device, img image.Image, mips int) (*Texture, error) {
	b := img.Bounds()
	w, h := uint32(b.Dx()), uint32(b.Dy())
	if w == 0 || h == 0 {
		return nil, verr.New(verr.CodeInvalid, "texture: изображение нулевого размера")
	}
	rgba := image.NewRGBA(b)
	draw.Draw(rgba, b, img, b.Min, draw.Src)
	tex, err := dev.NewTexture(w, h, FormatRGBA8Srgb, mips)
	if err != nil {
		return nil, err
	}
	if err := tex.Upload(rgba.Pix); err != nil {
		tex.Destroy()
		return nil, err
	}
	return tex, nil
}
