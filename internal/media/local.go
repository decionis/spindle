package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// RenderLocal applies the same deadline and input limits to the stand-alone
// CLI. Chafa is opt-in, receives bytes on stdin, and never receives a filename
// or a shell command. Its basic ASCII mode also works under NO_COLOR.
func RenderLocal(ctx context.Context, reader io.Reader, options Options, renderer string) (string, error) {
	if renderer != "builtin" && renderer != "chafa" {
		return "", errors.New("use builtin or chafa; native graphics require verified terminal capabilities")
	}
	s, _ := Open("", "local-render")
	value, err := s.job(ctx, func(ctx context.Context) (asset, error) {
		if renderer == "builtin" {
			out, err := render(ctx, reader, options)
			return asset{Data: out}, err
		}
		if options.Width < 8 || options.Width > 160 || options.Height < 1 || options.Height > 100 {
			return asset{}, errors.New("preview bounds must be 8–160 columns and 1–100 rows")
		}
		data, err := readBounded(ctx, reader)
		if err != nil {
			return asset{}, err
		}
		if _, _, err = inspect(data); err != nil {
			return asset{}, err
		}
		binary, err := exec.LookPath("chafa")
		if err != nil {
			return asset{}, errors.New("Chafa is not installed; use --renderer builtin for the built-in preview")
		}
		command := exec.CommandContext(ctx, binary, "--format=symbols", "--symbols=ascii", "--colors=none", fmt.Sprintf("--size=%dx%d", options.Width, options.Height), "--animate=off", "-")
		command.Stdin = bytes.NewReader(data)
		var output boundedOutput
		command.Stdout = &output
		if err = command.Run(); err != nil {
			if ctx.Err() != nil {
				return asset{}, ctx.Err()
			}
			return asset{}, errors.New("Chafa could not render this image; try --renderer builtin")
		}
		text := output.String()
		for _, b := range []byte(text) {
			if b != '\n' && (b < 32 || b > 126) {
				return asset{}, errors.New("Chafa returned unsupported control output")
			}
		}
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if len(lines) > options.Height {
			return asset{}, errors.New("Chafa output exceeds the viewport")
		}
		for _, line := range lines {
			if len(line) > options.Width {
				return asset{}, errors.New("Chafa output exceeds the viewport")
			}
		}
		return asset{Data: output.Bytes()}, nil
	})
	return string(value.Data), err
}

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 32*1024 {
		return 0, errors.New("renderer output exceeds its limit")
	}
	return b.Buffer.Write(p)
}
