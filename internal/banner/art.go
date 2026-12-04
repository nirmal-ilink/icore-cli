package banner

// The iCORE mark: the brand hexagon with the node network inside, drawn on an 18x21
// grid (one character per pixel below) and shaded like a sprite: a lit top-left edge,
// brand red (#D11F41), a shaded lower-right.
var markRows = []string{
	".......hhhh.......",
	".....hhrrrrrr.....",
	"...hhrrrrrrrrrr...",
	".hhrrrrrrrrrrrrrr.",
	"hrrLLrrrrrrrrwrrrr",
	"hrLLrrrrrrrrwwwrrr",
	"hrLrrrrrrrrrpwrrro",
	"hrrrrrrrrrrprrrrro",
	"hrrrrrrrrrprrrrrro",
	"hrrwrrrrwprrrrrrro",
	"hrwwwppwwwrrrrrrro",
	"rrrwrrrrwprrrrrrro",
	"rrrrrrrrrrprrrrrro",
	"rrrrrrrrrrrprrrrro",
	"rrrrrrrrrrrrpwrddo",
	"rrrrrrrrrrrrwwwddo",
	"rrrrrrrrrrrrdwdddo",
	".rrrrrrrrrdddddoo.",
	"...rrrrrdddoooo...",
	".....rdddoooo.....",
	".......oooo.......",
}

var markPalette = map[byte]Pixel{
	'h': Color(232, 66, 92),   // lit edge
	'L': Color(247, 120, 140), // glint
	'r': Color(209, 31, 65),   // brand red
	'd': Color(168, 22, 52),   // shaded facet
	'o': Color(122, 14, 38),   // shadow edge
	'w': Color(255, 255, 255), // node
	'p': Color(252, 214, 222), // link
}

// Mark returns the iCORE mark.
func Mark() *Canvas {
	c := NewCanvas(len(markRows[0]), len(markRows))
	for y, row := range markRows {
		for x := 0; x < len(row); x++ {
			if p, ok := markPalette[row[x]]; ok {
				c.Set(x, y, p)
			}
		}
	}
	return c
}

// glyphs is a pixel font, five units tall, for the letters of the wordmark.
var glyphs = map[rune][]string{
	'i': {"#", ".", "#", "#", "#"},
	'C': {".###", "#...", "#...", "#...", ".###"},
	'O': {".##.", "#..#", "#..#", "#..#", ".##."},
	'R': {"###.", "#..#", "###.", "#.#.", "#..#"},
	'E': {"####", "#...", "###.", "#...", "####"},
}

// Wordmark draws text in the pixel font, each font unit scale x scale pixels, in the
// terminal's foreground colour with a one-pixel shadow down and to the right. The dot of
// a lowercase i is brand red, as in the iCORE logotype.
func Wordmark(text string, scale int) *Canvas {
	const gap = 1 // font units between letters
	w := 0
	for i, r := range text {
		if i > 0 {
			w += gap
		}
		w += len(glyphs[r][0])
	}
	c := NewCanvas(w*scale+1, 5*scale+1)
	shadow := Color(72, 72, 78)
	red := Color(209, 31, 65)
	draw := func(withShadow bool) {
		x := 0
		for _, r := range text {
			g := glyphs[r]
			for row, line := range g {
				for col := 0; col < len(line); col++ {
					if line[col] != '#' {
						continue
					}
					p := Ink
					if r == 'i' && row == 0 {
						p = red
					}
					for dy := 0; dy < scale; dy++ {
						for dx := 0; dx < scale; dx++ {
							px, py := (x+col)*scale+dx, row*scale+dy
							if withShadow {
								c.Set(px+1, py+1, shadow)
							} else {
								c.Set(px, py, p)
							}
						}
					}
				}
			}
			x += len(g[0]) + gap
		}
	}
	draw(true)
	draw(false)
	return c
}
