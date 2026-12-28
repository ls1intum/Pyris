package slides

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/ingest/job"
)

func decodePDF(path, data string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	return errors.Join(err, file.Close())
}

func extractPDF(ctx context.Context, path string) ([]string, error) {
	// The structured formats split a line at every font change, which breaks
	// words with a ligature. Plain text keeps the line. It ends a page with a
	// form feed on its own line and separates blocks with an empty line.
	output, err := drawPDF(ctx, "-F", "txt", "-o", "-", path)
	if err != nil {
		if output == nil {
			return nil, err
		}
		slog.WarnContext(ctx, "PDF has defects, using its readable content", "error", err)
	}
	var texts []string
	var page strings.Builder
	for line := range strings.Lines(string(output)) {
		switch line {
		case "\f\n":
			texts = append(texts, page.String())
			page.Reset()
		case "\n":
		default:
			page.WriteString(line)
		}
	}
	return texts, nil
}

// drawPDF returns the output together with the error if MuPDF skipped a broken
// part, such as a missing resource, but still drew every page. Common PDF
// viewers show such files without a warning.
func drawPDF(ctx context.Context, args ...string) ([]byte, error) {
	output, err := job.Command(ctx, "mutool", append([]string{"draw", "-q"}, args...)...)
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || len(output) == 0 || strings.Contains(err.Error(), "cannot draw")) {
		return nil, err
	}
	return output, err
}

func renderPDFPage(ctx context.Context, path string, page int) (string, error) {
	// Slides fit into the size limit at 360 dpi. A poster would need gigabytes.
	raw, err := drawPDF(ctx, "-F", "png", "-r", "360", "-w", "10000", "-h", "10000", "-o", "-", path, strconv.Itoa(page))
	if raw == nil {
		return "", err
	}
	image, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image, &jpeg.Options{Quality: 95}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encoded.Bytes()), nil
}
