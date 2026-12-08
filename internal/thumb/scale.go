package thumb

import (
	"image"
	"image/color"

	xdraw "golang.org/x/image/draw"
)

// scaleDown shrinks src to dstW×dstH with an area-average (box) filter. A box
// filter is the right kernel for large downscales: every source pixel
// contributes exactly once, so it neither aliases like nearest/bilinear
// sampling nor costs what a wide Catmull-Rom kernel costs on a 12-megapixel
// photo. It has fast paths for the image types Go's decoders produce; anything
// else falls back to CatmullRom.
func scaleDown(src image.Image, dstW, dstH int) image.Image {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	if b.Dx() <= 0 || b.Dy() <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}

	switch s := src.(type) {
	case *image.YCbCr:
		scaleYCbCr(s, dst)
		return dst
	case *image.RGBA:
		scaleRGBA(s.Bounds(), s.Pix, s.Stride, dst, true)
		return dst
	case *image.NRGBA:
		scaleRGBA(s.Bounds(), s.Pix, s.Stride, dst, false)
		return dst
	case *image.Gray:
		scaleGray(s, dst)
		return dst
	}

	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	return dst
}

func scaleYCbCr(s *image.YCbCr, dst *image.NRGBA) {
	b := s.Bounds()
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < dh; y++ {
		sy0 := b.Min.Y + y*b.Dy()/dh
		sy1 := b.Min.Y + (y+1)*b.Dy()/dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < dw; x++ {
			sx0 := b.Min.X + x*b.Dx()/dw
			sx1 := b.Min.X + (x+1)*b.Dx()/dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var sumY, sumCb, sumCr int64
			var n int64
			for yy := sy0; yy < sy1; yy++ {
				for xx := sx0; xx < sx1; xx++ {
					sumY += int64(s.Y[s.YOffset(xx, yy)])
					sumCb += int64(s.Cb[s.COffset(xx, yy)])
					sumCr += int64(s.Cr[s.COffset(xx, yy)])
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.Set(x, y, color.YCbCr{
				Y:  uint8(sumY / n),
				Cb: uint8(sumCb / n),
				Cr: uint8(sumCr / n),
			})
		}
	}
}

// scaleRGBA averages RGBA pixels in place. premultiplied selects the source
// layout: *image.RGBA stores premultiplied color, *image.NRGBA does not.
func scaleRGBA(b image.Rectangle, pix []uint8, stride int, dst *image.NRGBA, premultiplied bool) {
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < dh; y++ {
		sy0 := b.Min.Y + y*b.Dy()/dh
		sy1 := b.Min.Y + (y+1)*b.Dy()/dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < dw; x++ {
			sx0 := b.Min.X + x*b.Dx()/dw
			sx1 := b.Min.X + (x+1)*b.Dx()/dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var r, g, bl, a, n int64
			for yy := sy0; yy < sy1; yy++ {
				off := (yy-b.Min.Y)*stride + (sx0-b.Min.X)*4
				for xx := sx0; xx < sx1; xx++ {
					r += int64(pix[off])
					g += int64(pix[off+1])
					bl += int64(pix[off+2])
					a += int64(pix[off+3])
					off += 4
					n++
				}
			}
			if n == 0 {
				continue
			}
			c := color.NRGBA64{
				R: uint16(r / n * 257),
				G: uint16(g / n * 257),
				B: uint16(bl / n * 257),
				A: uint16(a / n * 257),
			}
			if premultiplied && c.A > 0 && c.A < 0xffff {
				c.R = uint16(int(c.R) * 0xffff / int(c.A))
				c.G = uint16(int(c.G) * 0xffff / int(c.A))
				c.B = uint16(int(c.B) * 0xffff / int(c.A))
			}
			dst.Set(x, y, c)
		}
	}
}

func scaleGray(s *image.Gray, dst *image.NRGBA) {
	b := s.Bounds()
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < dh; y++ {
		sy0 := b.Min.Y + y*b.Dy()/dh
		sy1 := b.Min.Y + (y+1)*b.Dy()/dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < dw; x++ {
			sx0 := b.Min.X + x*b.Dx()/dw
			sx1 := b.Min.X + (x+1)*b.Dx()/dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var sum, n int64
			for yy := sy0; yy < sy1; yy++ {
				off := s.PixOffset(sx0, yy)
				for xx := sx0; xx < sx1; xx++ {
					sum += int64(s.Pix[off])
					off++
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.Set(x, y, color.Gray{Y: uint8(sum / n)})
		}
	}
}
