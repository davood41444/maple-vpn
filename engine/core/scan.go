package core

import (
	"cmp"
	"errors"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

var errNoCode = errors.New("no code")

// Scan finds a QR code in a grey picture, one byte per pixel, and returns the link in it. The error is "no code" or
// "bad link". A camera sends many pictures: there each one gets a quick look. A single picture gets a thorough one.
func Scan(pix []byte, width, height, stride int, thorough bool) (string, error) {
	if width < 21 || height < 21 || stride < width || len(pix) < stride*(height-1)+width {
		return "", errNoCode
	}
	g := grey{pix, width, height, stride}
	long := max(width, height)
	// The noise of a camera and of a compressed picture disappears when it is made smaller, a tiny picture is read
	// better when it is made bigger. No size reads everything, these together do.
	sizes := []int{640, 853, 427, long}
	if thorough {
		sizes = []int{1100, long, 700, 1700, 450, 2 * long, 3 * long}
	}
	for _, s := range sizes {
		if s > 2200 || s > long && long >= 800 {
			continue
		}
		p := g
		if s != long {
			p = g.resized(max(1, width*s/long), max(1, height*s/long))
		}
		text := p.read(false, false)
		if text == "" && thorough {
			text = cmp.Or(p.read(false, true), p.read(true, false), p.read(true, true))
		}
		if text != "" {
			return ParseLink(text)
		}
	}
	return "", errNoCode
}

type grey struct {
	pix           []byte
	width, height int
	stride        int
}

// read returns the text of a code in the picture, or "".
func (g grey) read(global, inverted bool) (text string) {
	defer func() {
		if recover() != nil { // a strange picture must not end the app
			text = ""
		}
	}()
	var source gozxing.LuminanceSource
	source, err := gozxing.NewPlanarYUVLuminanceSource(g.pix, g.stride, g.height, 0, 0, g.width, g.height, false)
	if err != nil {
		return ""
	}
	if inverted {
		source = source.Invert()
	}
	binarizer := gozxing.NewHybridBinarizer(source)
	if global {
		binarizer = gozxing.NewGlobalHistgramBinarizer(source)
	}
	picture, err := gozxing.NewBinaryBitmap(binarizer)
	if err != nil {
		return ""
	}
	result, err := qrcode.NewQRCodeReader().Decode(picture, map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		return ""
	}
	return result.GetText()
}

// resized averages when the picture gets smaller and interpolates when it gets bigger.
func (g grey) resized(width, height int) grey {
	out := grey{make([]byte, width*height), width, height, width}
	if width < g.width {
		for y := range height {
			top, bottom := y*g.height/height, max((y+1)*g.height/height, y*g.height/height+1)
			for x := range width {
				left, right := x*g.width/width, max((x+1)*g.width/width, x*g.width/width+1)
				sum := 0
				for v := top; v < bottom; v++ {
					for _, p := range g.pix[v*g.stride+left : v*g.stride+right] {
						sum += int(p)
					}
				}
				out.pix[y*width+x] = byte(sum / ((bottom - top) * (right - left)))
			}
		}
		return out
	}
	for y := range height {
		fy := max(0, (float64(y)+.5)*float64(g.height)/float64(height)-.5)
		y0 := min(int(fy), g.height-1)
		y1, dy := min(y0+1, g.height-1), fy-float64(y0)
		for x := range width {
			fx := max(0, (float64(x)+.5)*float64(g.width)/float64(width)-.5)
			x0 := min(int(fx), g.width-1)
			x1, dx := min(x0+1, g.width-1), fx-float64(x0)
			at := func(x, y int) float64 { return float64(g.pix[y*g.stride+x]) }
			out.pix[y*width+x] = byte((at(x0, y0)*(1-dx)+at(x1, y0)*dx)*(1-dy) + (at(x0, y1)*(1-dx)+at(x1, y1)*dx)*dy)
		}
	}
	return out
}
