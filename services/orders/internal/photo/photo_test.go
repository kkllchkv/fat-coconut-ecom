package photo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

// picture: левая половина красная, правая прозрачная.
func picture(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w / 2 {
			img.Set(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	return img
}

func encode(t *testing.T, img image.Image, asJPEG bool) []byte {
	t.Helper()
	var out bytes.Buffer
	err := png.Encode(&out, img)
	if asJPEG {
		out.Reset()
		err = jpeg.Encode(&out, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// withExif вставляет в JPEG блок EXIF, где записан поворот и ещё секрет.
func withExif(file []byte, orientation uint16) []byte {
	tiff := []byte("MM\x00*\x00\x00\x00\x08\x00\x01")
	tiff = binary.BigEndian.AppendUint16(tiff, 0x0112)
	tiff = append(tiff, 0, 3, 0, 0, 0, 1)
	tiff = binary.BigEndian.AppendUint16(tiff, orientation)
	tiff = append(tiff, "\x00\x00\x00\x00\x00\x00SECRET-PLACE"...)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, file[:2]...)
	out = append(out, 0xFF, 0xE1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(segment)+2))
	out = append(out, segment...)
	return append(out, file[2:]...)
}

func TestNormalize(t *testing.T) {
	raw, err := Normalize(encode(t, picture(3200, 1000), false))
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || format != "jpeg" || img.Bounds().Size() != image.Pt(1600, 500) {
		t.Fatal(err, format, img.Bounds())
	}
	if r, g, _, _ := img.At(1500, 250).RGBA(); r < 0xf000 || g < 0xf000 {
		t.Fatal("прозрачное должно стать белым")
	}

	// 6 значит, что кадр надо повернуть вправо: левая красная половина окажется сверху.
	raw, err = Normalize(append(withExif(encode(t, picture(400, 200), true), 6), "<script>"...))
	if err != nil {
		t.Fatal(err)
	}
	img, _, _ = image.Decode(bytes.NewReader(raw))
	if img.Bounds().Size() != image.Pt(200, 400) {
		t.Fatal(img.Bounds())
	}
	if r, g, _, _ := img.At(100, 50).RGBA(); r < 0xe000 || g > 0x2000 {
		t.Fatal("красное должно быть сверху")
	}
	if bytes.Contains(raw, []byte("SECRET")) || bytes.Contains(raw, []byte("script")) {
		t.Fatal("скрытые данные должны пропасть")
	}
}

func TestNormalizeRejects(t *testing.T) {
	good := encode(t, picture(40, 40), false)
	bomb := bytes.Clone(good) // заголовок обещает 50000x50000
	binary.BigEndian.PutUint32(bomb[16:], 50000)
	binary.BigEndian.PutUint32(bomb[20:], 50000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	for name, file := range map[string][]byte{"обрезан": good[:len(good)/2], "бомба": bomb} {
		var invalid service.ValidationError
		if _, err := Normalize(file); !errors.As(err, &invalid) || invalid.Field != "photo" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, file := range []string{"", "GIF89a\x01\x00\x01\x00", "<svg xmlns='http://www.w3.org/2000/svg'/>", "%PDF-1.7", "MZ\x90"} {
		if _, err := Normalize([]byte(file)); !errors.Is(err, service.ErrPhotoType) {
			t.Errorf("%q: %v", file, err)
		}
	}
}
