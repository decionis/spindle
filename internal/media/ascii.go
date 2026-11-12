// Package media provides a bounded local-image preview. It never executes or
// fetches attachment content and never emits control bytes from image metadata.
package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"
)

func Render(reader io.Reader, width int, truecolor bool) (string, error) {
	if width < 8 || width > 160 {
		return "", errors.New("width must be between 8 and 160 columns")
	}
	b, err := io.ReadAll(io.LimitReader(reader, 10*1024*1024+1))
	if err != nil {
		return "", err
	}
	if len(b) > 10*1024*1024 {
		return "", errors.New("image exceeds 10 MiB")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 {
		return "", errors.New("image dimensions must be at most 4096 × 4096")
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	bounds := im.Bounds()
	height := max(1, min(100, config.Height*width/config.Width/2))
	ramp := " .:-=+*#%@"
	var out strings.Builder
	for row := 0; row < height; row++ {
		for col := 0; col < width; col++ {
			x := bounds.Min.X + col*config.Width/width
			y := bounds.Min.Y + row*2*config.Height/(height*2)
			y2 := min(bounds.Max.Y-1, bounds.Min.Y+(row*2+1)*config.Height/(height*2))
			r, g, b, _ := im.At(x, y).RGBA()
			r2, g2, b2, _ := im.At(x, y2).RGBA()
			if truecolor {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", r>>8, g>>8, b>>8, r2>>8, g2>>8, b2>>8)
			} else {
				luma := (299*(r+r2) + 587*(g+g2) + 114*(b+b2)) / 2000
				index := min(len(ramp)-1, int(luma)*len(ramp)/65536)
				out.WriteByte(ramp[index])
			}
		}
		if truecolor {
			out.WriteString("\x1b[0m")
		}
		out.WriteByte('\n')
	}
	return out.String(), nil
}
