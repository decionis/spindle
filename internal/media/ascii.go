// Package media provides explicit, bounded image previews. Image metadata is
// never interpreted as terminal commands, HTML, or a shell command.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"strings"

	"spindle.local/spindle/internal/domain"
)

type Options struct {
	Width, Height int
	Mode          string // ascii, truecolor, or png; no terminal capability is assumed
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func readBounded(ctx context.Context, reader io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, domain.MaxMediaBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > domain.MaxMediaBytes {
		return nil, errors.New("image exceeds 10 MiB")
	}
	return b, ctx.Err()
}

func inspect(b []byte) (image.Config, string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return config, "", errors.New("use a valid PNG, JPEG or GIF image")
	}
	types := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif"}
	mime := types[format]
	if mime == "" {
		return config, "", errors.New("this image format has no preview")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 65535 || config.Height > 65535 || int64(config.Width)*int64(config.Height) > domain.MaxImagePixels {
		return config, "", errors.New("image exceeds 16 megapixels")
	}
	return config, mime, nil
}

// Render keeps the original CLI contract. The service and TUI also supply a
// height, deadline, cancellation and a shared worker budget.
func Render(reader io.Reader, width int, truecolor bool) (string, error) {
	mode := "ascii"
	if truecolor {
		mode = "truecolor"
	}
	return RenderLocal(context.Background(), reader, Options{Width: width, Height: 100, Mode: mode}, "builtin")
}

func render(ctx context.Context, reader io.Reader, options Options) ([]byte, error) {
	if options.Mode != "ascii" && options.Mode != "truecolor" && options.Mode != "png" {
		return nil, errors.New("unsupported preview mode; use ascii, truecolor or png")
	}
	maxWidth, maxHeight := 160, 100
	if options.Mode == "png" {
		maxWidth, maxHeight = 1280, 960
	}
	if options.Width < 8 || options.Width > maxWidth || options.Height < 1 || options.Height > maxHeight {
		return nil, fmt.Errorf("preview bounds must be 8–%d columns and 1–%d rows", maxWidth, maxHeight)
	}
	b, err := readBounded(ctx, reader)
	if err != nil {
		return nil, err
	}
	config, _, err := inspect(b)
	if err != nil {
		return nil, err
	}
	im, _, err := image.Decode(contextReader{ctx, bytes.NewReader(b)})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cell := 2
	if options.Mode == "png" {
		cell = 1
	}
	width := options.Width
	height := max(1, config.Height*width/config.Width/cell)
	if height > options.Height {
		height = options.Height
		width = max(1, min(width, config.Width*height*cell/config.Height))
	}
	bounds := im.Bounds()
	if options.Mode == "png" {
		// Re-encode a single scaled frame. Never forward source metadata or animation.
		preview := image.NewNRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for x := 0; x < width; x++ {
				preview.Set(x, y, im.At(bounds.Min.X+x*config.Width/width, bounds.Min.Y+y*config.Height/height))
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, preview); err != nil {
			return nil, err
		}
		return out.Bytes(), ctx.Err()
	}
	ramp := " .:-=+*#%@"
	var out strings.Builder
	for row := 0; row < height; row++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for col := 0; col < width; col++ {
			x := bounds.Min.X + col*config.Width/width
			y := bounds.Min.Y + row*config.Height/height
			y2 := min(bounds.Max.Y-1, bounds.Min.Y+(row*2+1)*config.Height/(height*2))
			r, g, b, _ := im.At(x, y).RGBA()
			r2, g2, b2, _ := im.At(x, y2).RGBA()
			if options.Mode == "truecolor" {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", r>>8, g>>8, b>>8, r2>>8, g2>>8, b2>>8)
			} else {
				luma := (299*(r+r2) + 587*(g+g2) + 114*(b+b2)) / 2000
				out.WriteByte(ramp[min(len(ramp)-1, int(luma)*len(ramp)/65536)])
			}
		}
		if options.Mode == "truecolor" {
			out.WriteString("\x1b[0m")
		}
		out.WriteByte('\n')
	}
	return []byte(out.String()), ctx.Err()
}
