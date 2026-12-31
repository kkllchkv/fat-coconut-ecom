// Package photo приводит фотографию покупателя к одному безопасному виду.
//
// Файл всегда декодируется и сохраняется заново. Так отсеивается всё, что только называется картинкой,
// и пропадают скрытые данные: место съёмки, модель телефона, приклеенный в конец чужой файл.
package photo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // учит image.Decode читать PNG

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // учит image.Decode читать WebP

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const (
	maxPixels = 25_000_000 // крошечный файл может разворачиваться в гигабайты памяти
	maxSide   = 1600
	quality   = 85
)

// slots: одна большая фотография занимает в памяти до 100 МБ, поэтому обрабатываем не больше двух сразу.
var slots = make(chan struct{}, 2)

// Normalize определяет формат по содержимому и возвращает JPEG не больше maxSide по стороне.
func Normalize(file []byte) ([]byte, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(file))
	if errors.Is(err, image.ErrFormat) {
		return nil, service.ErrPhotoType
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return nil, broken("the file is damaged")
	}
	if config.Width > maxPixels/config.Height {
		return nil, broken("more than 25 megapixels")
	}
	slots <- struct{}{}
	defer func() { <-slots }()
	source, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, broken("the file is damaged")
	}

	size := source.Bounds().Size()
	if longest := max(size.X, size.Y); longest > maxSide {
		size = image.Pt(max(1, size.X*maxSide/longest), max(1, size.Y*maxSide/longest))
	}
	small := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src) // у JPEG нет прозрачности
	draw.BiLinear.Scale(small, small.Bounds(), source, source.Bounds(), draw.Over, nil)

	var out bytes.Buffer
	err = jpeg.Encode(&out, rotate(small, orientation(file)), &jpeg.Options{Quality: quality})
	return out.Bytes(), err
}

func broken(reason string) error { return service.ValidationError{Field: "photo", Reason: reason} }

// rotate ставит кадр ровно. Телефон хранит его как снял, а поворот записывает числом от 1 до 8.
func rotate(src *image.RGBA, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	size := image.Rect(0, 0, w, h)
	if orientation >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			var to image.Point
			switch orientation {
			case 2:
				to = image.Pt(w-1-x, y)
			case 3:
				to = image.Pt(w-1-x, h-1-y)
			case 4:
				to = image.Pt(x, h-1-y)
			case 5:
				to = image.Pt(y, x)
			case 6:
				to = image.Pt(h-1-y, x)
			case 7:
				to = image.Pt(h-1-y, w-1-x)
			case 8:
				to = image.Pt(y, w-1-x)
			}
			dst.SetRGBA(to.X, to.Y, src.RGBAAt(x, y))
		}
	}
	return dst
}

// orientation ищет поворот в данных EXIF внутри JPEG. Если что-то не так, кадр остаётся как есть.
func orientation(file []byte) int {
	if len(file) < 2 || file[0] != 0xFF || file[1] != 0xD8 {
		return 1
	}
	for file = file[2:]; len(file) >= 4 && file[0] == 0xFF && file[1] != 0xDA; {
		length := int(binary.BigEndian.Uint16(file[2:]))
		if length < 2 || len(file) < 2+length {
			return 1
		}
		segment := file[4 : 2+length]
		if tiff, found := bytes.CutPrefix(segment, []byte("Exif\x00\x00")); found && file[1] == 0xE1 {
			return tiffOrientation(tiff)
		}
		file = file[2+length:]
	}
	return 1
}

func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	start := uint64(order.Uint32(tiff[4:]))
	if start+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[start+2:]
	for range order.Uint16(tiff[start:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			return int(order.Uint16(entries[8:]))
		}
		entries = entries[12:]
	}
	return 1
}
