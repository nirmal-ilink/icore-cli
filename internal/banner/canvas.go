// Package banner draws icore's welcome art in a terminal: the iCORE mark and the
// wordmark as pixel art, two pixels per character cell with half-block characters.
//
//	canvas.go  the pixel canvas and its terminal rendering (truecolor or 256 colours)
//	art.go     the iCORE mark and the wordmark font
//
// Pixels are transparent, a fixed colour, or Ink: the terminal's own foreground colour,
// so the wordmark stays readable on dark and light backgrounds alike.
package banner

import (
	"fmt"
	"strings"
)

// RGB is a 24-bit colour.
type RGB struct{ R, G, B uint8 }

type kind uint8

const (
	clear kind = iota
	solid
	ink
)

// Pixel is one canvas pixel.
type Pixel struct {
	k kind
	c RGB
}

var (
	// Clear is a transparent pixel: the terminal background shows through.
	Clear = Pixel{}
	// Ink is the terminal's foreground colour.
	Ink = Pixel{k: ink}
)

// Color returns a solid pixel.
func Color(r, g, b uint8) Pixel { return Pixel{k: solid, c: RGB{r, g, b}} }

// Canvas is a grid of pixels. Its height is rounded up to an even number, since each
// character cell shows two pixels, one above the other.
type Canvas struct {
	W, H int
	px   []Pixel
}

// NewCanvas returns a transparent canvas.
func NewCanvas(w, h int) *Canvas {
	if h%2 == 1 {
		h++
	}
	return &Canvas{W: w, H: h, px: make([]Pixel, w*h)}
}

// Set colours one pixel; points outside the canvas are ignored.
func (c *Canvas) Set(x, y int, p Pixel) {
	if x >= 0 && y >= 0 && x < c.W && y < c.H {
		c.px[y*c.W+x] = p
	}
}

func (c *Canvas) at(x, y int) Pixel { return c.px[y*c.W+x] }

// Draw copies src onto c with its top-left corner at (x, y); clear pixels are skipped.
func (c *Canvas) Draw(src *Canvas, x, y int) {
	for j := 0; j < src.H; j++ {
		for i := 0; i < src.W; i++ {
			if p := src.at(i, j); p.k != clear {
				c.Set(x+i, y+j, p)
			}
		}
	}
}

// Mode is how many colours the terminal can show.
type Mode int

const (
	// TrueColor uses 24-bit colour escapes.
	TrueColor Mode = iota
	// Color256 maps colours to the xterm 256-colour palette.
	Color256
)

// Lines renders the canvas as terminal lines, H/2 of them, each W columns wide. Every
// line ends with a reset, so nothing leaks into what follows.
func (c *Canvas) Lines(m Mode) []string {
	out := make([]string, 0, c.H/2)
	for y := 0; y < c.H; y += 2 {
		var b strings.Builder
		for x := 0; x < c.W; x++ {
			b.WriteString(cell(c.at(x, y), c.at(x, y+1), m))
		}
		b.WriteString("\033[0m")
		out = append(out, b.String())
	}
	return out
}

// cell draws one character for a top and a bottom pixel. The terminal's foreground
// (ink) can only be used as the text colour, so an ink half is always the glyph and a
// colour beside it becomes the background.
func cell(top, bot Pixel, m Mode) string {
	const reset = "\033[0m"
	switch {
	case top.k == clear && bot.k == clear:
		return reset + " "
	case bot.k == clear:
		return reset + fg(top, m) + "\u2580"
	case top.k == clear:
		return reset + fg(bot, m) + "\u2584"
	case top == bot:
		return reset + fg(top, m) + "\u2588"
	case top.k == ink:
		return reset + fg(top, m) + sgr(48, bot.c, m) + "\u2580"
	case bot.k == ink:
		return reset + fg(bot, m) + sgr(48, top.c, m) + "\u2584"
	default:
		return reset + fg(top, m) + sgr(48, bot.c, m) + "\u2580"
	}
}

func fg(p Pixel, m Mode) string {
	if p.k == ink {
		return "\033[39m"
	}
	return sgr(38, p.c, m)
}

func sgr(base int, c RGB, m Mode) string {
	if m == Color256 {
		return fmt.Sprintf("\033[%d;5;%dm", base, To256(c))
	}
	return fmt.Sprintf("\033[%d;2;%d;%d;%dm", base, c.R, c.G, c.B)
}

// To256 maps a colour to the nearest entry of the xterm 256-colour palette (the 6x6x6
// cube or the grey ramp).
func To256(c RGB) int {
	level := func(v uint8) int {
		if v < 48 {
			return 0
		}
		if v < 115 {
			return 1
		}
		return int(v-35) / 40
	}
	r, g, b := level(c.R), level(c.G), level(c.B)
	cube := 16 + 36*r + 6*g + b
	steps := []int{0, 95, 135, 175, 215, 255}
	cr, cg, cb := steps[r], steps[g], steps[b]
	// A grey that is closer than the cube colour wins.
	avg := (int(c.R) + int(c.G) + int(c.B)) / 3
	gi := (avg - 3) / 10
	if gi < 0 {
		gi = 0
	}
	if gi > 23 {
		gi = 23
	}
	gv := 8 + gi*10
	dist := func(r2, g2, b2 int) int {
		dr, dg, db := int(c.R)-r2, int(c.G)-g2, int(c.B)-b2
		return dr*dr + dg*dg + db*db
	}
	if dist(gv, gv, gv) < dist(cr, cg, cb) {
		return 232 + gi
	}
	return cube
}
