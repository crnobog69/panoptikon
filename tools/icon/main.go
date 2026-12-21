// icon draws the Panoptikon mark into the .ico files Iris uses. Run it again only when the
// mark changes: go run ./tools/icon
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"

	"golang.org/x/image/vector"
)

const kappa = 0.5522847498

func main() {
	ground, light, amber := color.RGBA{0x12, 0x15, 0x19, 255}, color.RGBA{0xe2, 0xe5, 0xe9, 255}, color.RGBA{0xf5, 0xb8, 0x3d, 255}
	for name, ink := range map[string]color.RGBA{"iris/cmd/iris-tray/iris.ico": light, "iris/cmd/iris-tray/iris-game.ico": amber} {
		if err := os.WriteFile(name, ico(ground, ink), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func draw1(size int, ground, ink color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	s := float32(size)
	fill := func(c color.RGBA, f func(z *vector.Rasterizer)) {
		z := vector.NewRasterizer(size, size)
		f(z)
		z.DrawOp = draw.Over
		z.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
	}
	fill(ground, func(z *vector.Rasterizer) { // a tile with round corners, so it shows on light and dark bars
		r := s * 0.2
		k := r * (1 - kappa)
		z.MoveTo(r, 0)
		z.LineTo(s-r, 0)
		z.CubeTo(s-k, 0, s, k, s, r)
		z.LineTo(s, s-r)
		z.CubeTo(s, s-k, s-k, s, s-r, s)
		z.LineTo(r, s)
		z.CubeTo(k, s, 0, s-k, 0, s-r)
		z.LineTo(0, r)
		z.CubeTo(0, k, k, 0, r, 0)
		z.ClosePath()
	})
	fill(ink, func(z *vector.Rasterizer) { // the mark, viewBox 374 320 509 679
		h := s * 0.76
		q := h / 679
		ox, oy := (s-509*q)/2, (s-h)/2
		x, y := func(v float32) float32 { return ox + (v-374)*q }, func(v float32) float32 { return oy + (v-320)*q }
		z.MoveTo(x(374), y(320))
		z.LineTo(x(699), y(320))
		z.CubeTo(x(699+184*kappa), y(320), x(883), y(537-217*kappa), x(883), y(537))
		z.CubeTo(x(883), y(537+217*kappa), x(686+197*kappa), y(754), x(686), y(754))
		z.LineTo(x(526), y(754))
		z.LineTo(x(526), y(882))
		z.LineTo(x(374), y(999))
		z.ClosePath()
		cx, cy, r := float32(633.7), float32(541), float32(81.3) // the eye, drawn the other way round so it stays empty
		z.MoveTo(x(cx), y(cy-r))
		z.CubeTo(x(cx-r*kappa), y(cy-r), x(cx-r), y(cy-r*kappa), x(cx-r), y(cy))
		z.CubeTo(x(cx-r), y(cy+r*kappa), x(cx-r*kappa), y(cy+r), x(cx), y(cy+r))
		z.CubeTo(x(cx+r*kappa), y(cy+r), x(cx+r), y(cy+r*kappa), x(cx+r), y(cy))
		z.CubeTo(x(cx+r), y(cy-r*kappa), x(cx+r*kappa), y(cy-r), x(cx), y(cy-r))
		z.ClosePath()
	})
	return img
}

func ico(ground, ink color.RGBA) []byte {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 256}
	var head, data bytes.Buffer
	le := func(b *bytes.Buffer, v ...any) {
		for _, x := range v {
			binary.Write(b, binary.LittleEndian, x)
		}
	}
	le(&head, uint16(0), uint16(1), uint16(len(sizes)))
	for _, n := range sizes {
		img := draw1(n, ground, ink)
		var one bytes.Buffer
		if n == 256 {
			png.Encode(&one, img)
		} else { // a plain bitmap, bottom row first, with an empty mask
			le(&one, uint32(40), int32(n), int32(2*n), uint16(1), uint16(32), uint32(0), uint32(0), int32(0), int32(0), uint32(0), uint32(0))
			for y := n - 1; y >= 0; y-- {
				for x := range n {
					c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
					one.Write([]byte{c.B, c.G, c.R, c.A})
				}
			}
			one.Write(make([]byte, (n+31)/32*4*n))
		}
		le(&head, uint8(n), uint8(n), uint8(0), uint8(0), uint16(1), uint16(32), uint32(one.Len()), uint32(6+16*len(sizes)+data.Len()))
		data.Write(one.Bytes())
	}
	return append(head.Bytes(), data.Bytes()...)
}
