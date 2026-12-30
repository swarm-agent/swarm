package tools

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"
	"sync"
)

// What a model gets of a picture is within the limits of internal/core/pictures.go, and leaves room there for others.
const (
	mostPixels = 25_000_000 // of a picture that is opened; that can take 15 bytes for each
	mostSide   = 2000       // pixels of the one that the model gets, and
	MostPNG    = 1_500_000  // bytes of it
)

// opening is held by whoever has a picture open: one at a time, because that takes memory.
var opening sync.Mutex

func isPicture(file string) bool {
	return strings.HasPrefix(file, "\x89PNG\r\n\x1a\n") || strings.HasPrefix(file, "\xff\xd8\xff") ||
		strings.HasPrefix(file, "GIF87a") || strings.HasPrefix(file, "GIF89a") || strings.HasPrefix(file, "RIFF") && len(file) >= 12 && file[8:12] == "WEBP"
}

// Picture makes what a model gets of a PNG, JPEG, WebP or GIF. What it says also goes to models that cannot look at it, so it
// gives no advice on what else to do with the file.
func Picture(file string) (Answer, error) { return PictureIn(file, MostPNG) }

// PictureIn is Picture with room for only so many bytes.
func PictureIn(file string, most int) (a Answer, err error) {
	how, kind, err := image.DecodeConfig(strings.NewReader(file))
	if err != nil {
		return a, fmt.Errorf("this picture is broken, or of a kind that cannot be read (%w)", err)
	}
	if how.Width < 1 || how.Height < 1 {
		return a, errors.New("this picture is broken: it has no size")
	}
	size := fmt.Sprintf("%d x %d pixels", how.Width, how.Height)
	if int64(how.Width)*int64(how.Height) > mostPixels {
		return a, fmt.Errorf("this picture has %s, and only those with up to %d million can be read", size, mostPixels/1_000_000)
	}
	a.Text = "A " + strings.ToUpper(kind) + " of " + size

	opening.Lock()
	defer opening.Unlock()
	whole := image.Rect(0, 0, how.Width, how.Height)
	p, moves, err := still(file, kind, whole)
	if err != nil {
		return Answer{}, fmt.Errorf("this picture is broken (%w)", err)
	}
	if moves {
		a.Text += ", " + FirstFrame
	}
	mark := markOf(file, kind)
	if mark != 1 {
		a.Text += ", turned upright as its EXIF mark says, which the file itself is not"
	}
	by := min(1, mostSide/float64(max(how.Width, how.Height)))
	if kind == "png" && mark == 1 && by == 1 && len(file) <= most {
		a.Pictures = [][]byte{[]byte(file)}
		return a, nil
	}
	for {
		width, height := max(1, int(math.Round(by*float64(how.Width)))), max(1, int(math.Round(by*float64(how.Height))))
		made := upright(smaller(p, whole, width, height), mark)
		var b bytes.Buffer
		if err := png.Encode(&b, made); err != nil {
			return Answer{}, err
		}
		if b.Len() <= most {
			if by < 1 {
				a.Text += fmt.Sprintf(", made smaller: %d x %d", made.Rect.Dx(), made.Rect.Dy())
			}
			a.Pictures = [][]byte{b.Bytes()}
			return a, nil
		}
		by *= min(0.9, math.Sqrt(float64(most)/float64(b.Len())))
	}
}

// smaller draws a picture with fewer pixels, or as many. Each one is the average of those that it stands for, so that
// thin lines and letters stay. from is all of the picture: what p does not have of it can be seen through.
func smaller(p image.Image, from image.Rectangle, width, height int) *image.RGBA {
	to := image.NewRGBA(image.Rect(0, 0, width, height))
	row := image.NewRGBA(image.Rect(0, 0, from.Dx(), 1))
	line, sum := make([]float32, 4*width), make([]float32, 4*width+4*width) // sum has two rows of the new one
	for y := range from.Dy() {
		clear(row.Pix)
		draw.Draw(row, row.Rect, p, image.Pt(from.Min.X, from.Min.Y+y), draw.Src)
		clear(line)
		for x := range from.Dx() {
			at, here, next := share(x, from.Dx(), width)
			for c, v := range row.Pix[4*x : 4*x+4] {
				line[4*at+c] += here * float32(v)
				if next > 0 {
					line[4*at+4+c] += next * float32(v)
				}
			}
		}
		at, here, next := share(y, from.Dy(), height)
		for i, v := range line {
			sum[i] += here * v
			sum[len(line)+i] += next * v
		}
		if (y+1)*height >= (at+1)*from.Dy() { // this row of the new one is complete
			for i, v := range sum[:len(line)] {
				to.Pix[at*to.Stride+i] = uint8(min(v+0.5, 255))
			}
			copy(sum, sum[len(line):])
			clear(sum[len(line):])
		}
	}
	return to
}

// share says on which of fewer pixels the nth of many falls, and how much of that one, and of the next, it makes up.
func share(n, many, fewer int) (at int, here, next float32) {
	at = n * fewer / many
	begin, end, edge := n*fewer, (n+1)*fewer, (at+1)*many
	if end <= edge {
		return at, float32(fewer) / float32(many), 0
	}
	return at, float32(edge-begin) / float32(many), float32(end-edge) / float32(many)
}
