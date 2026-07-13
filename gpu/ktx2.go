// SPDX-License-Identifier: MIT
//
// ktx2.go - чтение ktx2 текстур
//
// поддерживаются UASTC и ETC1S
// результат транскода - rgba8 sRGB текстура

package gpu

import (
	"encoding/binary"
	"github.com/org-fe/vulcgo/verr"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
	"github.com/org-fe/vulcgo/gpu/astc"
	"github.com/org-fe/vulcgo/gpu/etc1s"
)

const ktx2Magic = "\xabKTX 20\xbb\r\n\x1a\n"

// ktx2Level, индекс уровня mip (смещения относительно начала файла)
type ktx2Level struct {
	byteOffset             uint64
	byteLength             uint64
	uncompressedByteLength uint64
}

// ktx2Header, распарсенные поля заголовка KTX2 (после магии)
type ktx2Header struct {
	VkFormat         uint32
	PixelWidth       uint32
	PixelHeight      uint32
	LevelCount       uint32
	Supercompression uint32
}

// parseKTX2Header читает заголовок вручную без проблем с выравниванием
func parseKTX2Header(b []byte) ktx2Header {
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(b[off : off+4]) }
	return ktx2Header{
		VkFormat:         u32(0),
		PixelWidth:       u32(8),
		PixelHeight:      u32(12),
		LevelCount:       u32(28),
		Supercompression: u32(32),
	}
}

// LoadKTX2 декодирует ktx2 и загружает mip 0
func LoadKTX2(dev *Device, r io.Reader, mips int) (*Texture, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, verr.Wrap(verr.CodeIO, "ktx2: чтение", err)
	}
	return decodeKTX2(dev, data, mips)
}

// LoadKTX2File загружает ktx2 из файла
func LoadKTX2File(dev *Device, path string, mips int) (*Texture, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LoadKTX2(dev, f, mips)
}

// LoadKTX2Async запускает загрузку ktx2 через loader
func LoadKTX2Async(loader *Loader, dev *Device, path string, mips int) {
	loader.Go(path, func() (LoadFunc, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		tex, err := LoadKTX2(dev, f, mips)
		if err != nil {
			return nil, err
		}
		return func(_ *Device) (any, error) {
			return tex, nil
		}, nil
	})
}

func decodeKTX2(dev *Device, data []byte, mips int) (*Texture, error) {
	if len(data) < 12+68 {
		return nil, verr.New(verr.CodeInvalid, "ktx2: файл слишком мал")
	}
	if string(data[:12]) != ktx2Magic {
		return nil, verr.New(verr.CodeInvalid, "ktx2: неверная сигнатура")
	}
	h := parseKTX2Header(data[12 : 12+68])
	if h.PixelWidth == 0 || h.PixelHeight == 0 {
		return nil, verr.New(verr.CodeInvalid, "ktx2: нулевой размер")
	}
	if h.VkFormat != 0 {
		return nil, verr.Newf(verr.CodeUnsupported, "ktx2: не-Basis формат (vkFormat=%d) не поддерживается", h.VkFormat)
	}

	// ETC1S: транскодируем весь файл через Basis Universal
	if h.Supercompression == 1 {
		rgba, tw, th, err := etc1s.Transcode(data)
		if err != nil {
			return nil, verr.Wrap(verr.CodeParse, "ktx2: ETC1S транскод", err)
		}
		// размеры из транскодера (он корректно парсит KTX2-DFD), не из упрощённого заголовка
		if h.PixelWidth != 0 && h.PixelHeight != 0 &&
			(tw != int(h.PixelWidth) || th != int(h.PixelHeight)) {
			return nil, verr.Newf(verr.CodeInvalid, "ktx2: размер ETC1S %dx%d не совпадает с заголовком %dx%d", tw, th, h.PixelWidth, h.PixelHeight)
		}
		// mip-цепочка: transcoder отдаёт только базовый уровень, остальное сгенерит блит в ядре
		mipCount := mips
		if int(h.LevelCount) > mipCount {
			mipCount = int(h.LevelCount)
		}
		tex, err := dev.NewTexture(uint32(tw), uint32(th), FormatRGBA8Srgb, mipCount)
		if err != nil {
			return nil, err
		}
		if err := tex.Upload(rgba); err != nil {
			tex.Destroy()
			return nil, err
		}
		return tex, nil
	}

	// индексы уровней
	levelPos := 12 + 68 + 4
	if len(data) < levelPos+int(h.LevelCount)*24 {
		return nil, verr.New(verr.CodeInvalid, "ktx2: обрезанный индекс уровней")
	}
	levels := make([]ktx2Level, h.LevelCount)
	for i := range levels {
		p := levelPos + i*24
		levels[i].byteOffset = binary.LittleEndian.Uint64(data[p : p+8])
		levels[i].byteLength = binary.LittleEndian.Uint64(data[p+8 : p+16])
		levels[i].uncompressedByteLength = binary.LittleEndian.Uint64(data[p+16 : p+24])
	}

	// базовый уровень
	lv := levels[0]
	if lv.byteOffset+lv.byteLength > uint64(len(data)) {
		return nil, verr.New(verr.CodeInvalid, "ktx2: смещение уровня за пределами файла")
	}
	raw := data[lv.byteOffset : lv.byteOffset+lv.byteLength]

	decoded, err := superDecompress(h.Supercompression, raw, int(lv.uncompressedByteLength))
	if err != nil {
		return nil, err
	}
	rgba, err := transcodeUASTC(decoded, int(h.PixelWidth), int(h.PixelHeight))
	if err != nil {
		return nil, err
	}

	// число mip-уровней: максимум из запрошенного и реально в файле, хвост сгенерит блит в ядре
	mipCount := mips
	if int(h.LevelCount) > mipCount {
		mipCount = int(h.LevelCount)
	}

	tex, err := dev.NewTexture(h.PixelWidth, h.PixelHeight, FormatRGBA8Srgb, mipCount)
	if err != nil {
		return nil, err
	}
	if err := tex.Upload(rgba); err != nil {
		tex.Destroy()
		return nil, err
	}

	// грузим готовые mip-уровни из файла (если запрошено и они есть)
	for i := 1; i < len(levels) && i < mipCount; i++ {
		mlv := levels[i]
		if mlv.byteOffset+mlv.byteLength > uint64(len(data)) {
			break
		}
		mraw := data[mlv.byteOffset : mlv.byteOffset+mlv.byteLength]
		mdec, e := superDecompress(h.Supercompression, mraw, int(mlv.uncompressedByteLength))
		if e != nil {
			break
		}
		mw, mh := int(h.PixelWidth)>>uint(i), int(h.PixelHeight)>>uint(i)
		if mw == 0 {
			mw = 1
		}
		if mh == 0 {
			mh = 1
		}
		mrgba, e := transcodeUASTC(mdec, mw, mh)
		if e != nil {
			break
		}
		if err := tex.UploadMip(i, mrgba); err != nil {
			tex.Destroy()
			return nil, err
		}
	}
	return tex, nil
}

// superDecompress распаковывает уровень по схеме supercompression
func superDecompress(scheme uint32, raw []byte, uncompressed int) ([]byte, error) {
	switch scheme {
	case 0:
		return raw, nil
	case 2:
		zr, err := zstd.NewReader(nil)
		if err != nil {
			return nil, verr.Wrap(verr.CodeInit, "ktx2: создание zstd", err)
		}
		defer zr.Close()
		out, err := zr.DecodeAll(raw, make([]byte, 0, uncompressed))
		if err != nil {
			return nil, verr.Wrap(verr.CodeParse, "ktx2: zstd", err)
		}
		return out, nil
	default:
		return nil, verr.Newf(verr.CodeUnsupported, "ktx2: неподдерживаемая схема supercompression %d", scheme)
	}
}

// transcodeUASTC декодирует поток ASTC 4x4 блоков в RGBA8
func transcodeUASTC(blocks []byte, w, h int) ([]byte, error) {
	if len(blocks)%16 != 0 {
		return nil, verr.Newf(verr.CodeInvalid, "ktx2: размер ASTC-данных не кратен 16 (=%d)", len(blocks))
	}
	bx := (w + 3) / 4
	by := (h + 3) / 4
	if bx*by*16 != len(blocks) {
		return nil, verr.Newf(verr.CodeInvalid, "ktx2: число блоков %d не соответствует %dx%d", len(blocks)/16, w, h)
	}
	out := make([]byte, w*h*4)
	tmp := make([]byte, 64)
	for ty := 0; ty < by; ty++ {
		for tx := 0; tx < bx; tx++ {
			blk := blocks[(ty*bx+tx)*16 : (ty*bx+tx)*16+16]
			var b [16]byte
			copy(b[:], blk)
			if err := astc.Decode4x4(b, tmp); err != nil {
				return nil, verr.Wrapf(verr.CodeParse, err, "ktx2: декод блока (%d,%d)", tx, ty)
			}
			// раскладываем 4x4, обрезая края для некратных размеров
			for py := 0; py < 4; py++ {
				gy := ty*4 + py
				if gy >= h {
					continue
				}
				for px := 0; px < 4; px++ {
					gx := tx*4 + px
					if gx >= w {
						continue
					}
					src := py*16 + px*4
					dst := (gy*w + gx) * 4
					copy(out[dst:dst+4], tmp[src:src+4])
				}
			}
		}
	}
	return out, nil
}
