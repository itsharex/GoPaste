package detect

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// maxPixelBytes 限制单张解码画布或 GIF 全部索引帧的像素预算，不含编码数据
const maxPixelBytes = 128 << 20

var errImageBudget = errors.New("image: pixel budget exceeded")

// ImageConfig 在解码前按位深与画布尺寸检查像素预算，使用除法避免尺寸乘法溢出
func ImageConfig(data []byte) (image.Config, string, error) {
	cfg, format, _, err := inspectImage(data)
	return cfg, format, err
}

// inspectImage 只解析一次文件头和动画元数据，不为像素分配内存
func inspectImage(data []byte) (image.Config, string, bool, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, "", false, err
	}
	pixelBytes := 4
	switch cfg.ColorModel {
	case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
		pixelBytes = 8
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixelBytes/pixelBytes/cfg.Height {
		return image.Config{}, "", false, errImageBudget
	}
	switch format {
	case "gif":
		frames, err := gifFrames(data)
		return cfg, format, frames > 1, err
	case "webp":
		return cfg, format, len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&2 != 0, nil
	}
	return cfg, format, false, nil
}

// DecodePNG 先验证尺寸再完整解码，保留对截断数据与错误校验和的检查
func DecodePNG(data []byte) (image.Image, error) {
	if _, format, err := ImageConfig(data); err != nil {
		return nil, err
	} else if format != "png" {
		return nil, image.ErrFormat
	}
	return png.Decode(bytes.NewReader(data))
}

// ImageInfo 获取格式、像素与动画标记，无需展开 GIF 帧
func ImageInfo(data []byte) (format string, width, height int, animated bool) {
	cfg, format, animated, err := inspectImage(data)
	if err != nil {
		return "", 0, 0, false
	}
	return format, cfg.Width, cfg.Height, animated
}

// gifFrames 跳过颜色表、扩展块与压缩子块，限制 DecodeAll 持有的总像素和帧数
func gifFrames(data []byte) (int, error) {
	if len(data) < 13 {
		return 0, image.ErrFormat
	}
	paletteBytes := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 6 << (flags & 7)
	}
	pos := 13 + paletteBytes(data[10])
	frames, left := 0, maxPixelBytes
	for pos < len(data) {
		switch data[pos] {
		case 0x3b:
			if frames == 0 {
				return 0, image.ErrFormat
			}
			return frames, nil
		case 0x21:
			pos += 2
		case 0x2c:
			if len(data)-pos < 10 {
				return 0, image.ErrFormat
			}
			w := int(binary.LittleEndian.Uint16(data[pos+5:]))
			h := int(binary.LittleEndian.Uint16(data[pos+7:]))
			frames++
			if w == 0 || h == 0 || frames > 4096 || w > left/h {
				return 0, errImageBudget
			}
			left -= w * h
			// 图像描述符与本地颜色表之后还有一个 LZW 码长字节
			pos += 11 + paletteBytes(data[pos+9])
		default:
			return 0, image.ErrFormat
		}
		for pos < len(data) {
			n := int(data[pos])
			pos += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return 0, image.ErrFormat
}
