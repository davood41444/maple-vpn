package core

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

const scanLink = "https://sub.example.ca/s/AbCdEf012345678-_xYzAbC"

// every kind of code that people already have
var scanTexts = map[string]string{
	"page":      scanLink,
	"hiddify":   scanLink + "/sub",
	"sing-box":  "sing-box://import-remote-profile?url=https%3A%2F%2Fsub.example.ca%2Fs%2FAbCdEf012345678-_xYzAbC%2Fsing.json#ali",
	"json":      scanLink + "/sing.json",
	"maple":     "maple://import?url=https%3A%2F%2Fsub.example.ca%2Fs%2FAbCdEf012345678-_xYzAbC",
	"in a text": "سلام! این لینک شماست:\n" + scanLink + "\nممنون",
}

// scene looks at a code from somewhere: x, y in the picture -> place on the paper, in modules.
func scene(t testing.TB, text string, w, h int, back byte, place func(x, y float64) (float64, float64)) grey {
	code, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, 0, 0, map[gozxing.EncodeHintType]interface{}{gozxing.EncodeHintType_CHARACTER_SET: "UTF-8"})
	if err != nil {
		t.Fatal(err)
	}
	size := float64(code.GetWidth())
	g := grey{make([]byte, w*h), w, h, w}
	for y := range h {
		for x := range w {
			sum := 0.
			for _, d := range [][2]float64{{.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} { // soft edges
				u, v := place((float64(x)+d[0])/float64(w)-.5, (float64(y)+d[1])/float64(w)-.5*float64(h)/float64(w))
				u, v = u*size+size/2, v*size+size/2
				switch {
				case u < 0 || v < 0 || u >= size || v >= size:
					sum += float64(back)
				case code.Get(int(u), int(v)):
					sum += 20
				default:
					sum += 235
				}
			}
			g.pix[y*w+x] = byte(sum / 4)
		}
	}
	return g
}

func turned(angle, scale, tilt float64) func(x, y float64) (float64, float64) {
	s, c := math.Sincos(angle * math.Pi / 180)
	return func(x, y float64) (float64, float64) {
		z := 1 + tilt*x + tilt/2*y
		return (x*c - y*s) / scale / z, (x*s + y*c) / scale / z
	}
}

func (g grey) blurred(r int) grey {
	out := grey{make([]byte, len(g.pix)), g.width, g.height, g.width}
	for y := range g.height {
		for x := range g.width {
			sum, n := 0, 0
			for v := max(0, y-r); v <= min(g.height-1, y+r); v++ {
				for u := max(0, x-r); u <= min(g.width-1, x+r); u++ {
					sum, n = sum+int(g.pix[v*g.width+u]), n+1
				}
			}
			out.pix[y*g.width+x] = byte(sum / n)
		}
	}
	return out
}

func (g grey) each(f func(x, y int, p float64) float64) grey {
	out := grey{make([]byte, len(g.pix)), g.width, g.height, g.width}
	for i, p := range g.pix {
		out.pix[i] = byte(max(0, min(255, f(i%g.width, i/g.width, float64(p)))))
	}
	return out
}

func (g grey) jpeg(t testing.TB, quality int) grey {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, &image.Gray{Pix: g.pix, Stride: g.stride, Rect: image.Rect(0, 0, g.width, g.height)}, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	m, err := jpeg.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	return grey{m.(*image.Gray).Pix, g.width, g.height, m.(*image.Gray).Stride}
}

func TestScan(t *testing.T) {
	noise := func(level float64) func(x, y int, p float64) float64 {
		rnd := rand.New(rand.NewSource(1))
		return func(_, _ int, p float64) float64 { return p + rnd.NormFloat64()*level }
	}
	pictures := map[string]func(text string) grey{
		"straight":           func(s string) grey { return scene(t, s, 400, 400, 255, turned(0, .85, 0)) },
		"turned 17":          func(s string) grey { return scene(t, s, 600, 600, 255, turned(17, .6, 0)) },
		"turned 90":          func(s string) grey { return scene(t, s, 500, 500, 255, turned(90, .8, 0)) },
		"turned 200, tilted": func(s string) grey { return scene(t, s, 900, 700, 180, turned(200, .55, .25)) },
		"chat, 320 pixels":   func(s string) grey { return scene(t, s, 320, 320, 255, turned(0, .8, 0)).jpeg(t, 40) },
		"chat, 1280 pixels":  func(s string) grey { return scene(t, s, 1280, 1280, 255, turned(0, .9, 0)).jpeg(t, 25) },
		"big photo":          func(s string) grey { return scene(t, s, 3000, 2200, 120, turned(8, .4, .1)).each(noise(12)) },
		"blurred photo":      func(s string) grey { return scene(t, s, 1400, 1000, 150, turned(-12, .5, .1)).blurred(5) },
		"dark photo": func(s string) grey {
			dark := noise(3)
			return scene(t, s, 1200, 900, 90, turned(5, .5, 0)).each(func(x, y int, p float64) float64 { return dark(x, y, p*(.15+float64(x)/4000)) })
		},
		"screenshot of a phone": func(s string) grey {
			rnd := rand.New(rand.NewSource(1))
			return scene(t, s, 1080, 2340, 23, turned(0, .55, 0)).each(func(_, y int, p float64) float64 {
				if y < 500 && y%60 < 24 { // lines of text
					return 200 * rnd.Float64()
				}
				return p
			})
		},
		"light on dark": func(s string) grey {
			return scene(t, s, 700, 700, 235, turned(0, .7, 0)).each(func(_, _ int, p float64) float64 { return 255 - p })
		},
	}
	for kind, make := range pictures {
		for form, text := range scanTexts {
			t.Run(kind+"/"+form, func(t *testing.T) {
				t.Parallel()
				g := make(text)
				if link, err := Scan(g.pix, g.width, g.height, g.stride, true); link != scanLink {
					t.Errorf("%q %v", link, err)
				}
			})
		}
	}
	empty := scene(t, scanLink, 900, 900, 255, turned(0, .001, 0)).each(noise(30))
	start := time.Now()
	if _, err := Scan(empty.pix, 900, 900, 900, true); err == nil || err.Error() != "no code" {
		t.Error("nothing to see:", err)
	}
	t.Log("nothing in it", time.Since(start).Round(time.Millisecond))
	other := scene(t, "WIFI:S:home;T:WPA;P:secret;;", 400, 400, 255, turned(0, .8, 0))
	if _, err := Scan(other.pix, 400, 400, 400, true); err == nil || err.Error() != "bad link" {
		t.Error("another code:", err)
	}
	if _, err := Scan(nil, 0, 0, 0, true); err == nil {
		t.Error("no picture")
	}
	if _, err := Scan(make([]byte, 100), 50, 50, 50, true); err == nil {
		t.Error("cut off")
	}
}

// What the camera of a phone sees: the code somewhere in the middle, near or far, in a hand that is not quite still.
func TestScanCamera(t *testing.T) {
	const total = 120
	var read, spent atomic.Int64
	t.Run("pictures", func(t *testing.T) {
		for i := range total {
			t.Run("", func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewSource(int64(i)))
				angle, scale, tilt := rnd.Float64()*360, .16+rnd.Float64()*.3, rnd.Float64()*.4-.2
				g := scene(t, scanTexts["sing-box"], 1280, 720, byte(60+rnd.Intn(150)), turned(angle, scale, tilt)).blurred(rnd.Intn(3)).each(func(_, _ int, p float64) float64 { return p*.7 + rnd.NormFloat64()*8 })
				start := time.Now()
				link, _ := Scan(g.pix, g.width, g.height, g.stride, false)
				spent.Add(int64(time.Since(start)))
				if link == scanLink {
					read.Add(1)
				} else {
					t.Logf("missed: angle %.0f size %.2f tilt %.2f", angle, scale, tilt)
				}
			})
		}
	})
	t.Logf("%d of %d pictures read, %v each", read.Load(), total, (time.Duration(spent.Load()) / total).Round(time.Millisecond))
	if read.Load() < total*9/10 {
		t.Error("too few")
	}
}
