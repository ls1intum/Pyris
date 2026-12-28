package slides

// This file reads and draws a PDF with MuPDF.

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

// decodePDF writes the PDF from a request to path. data is Base64.
func decodePDF(path, data string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	return errors.Join(err, file.Close())
}

// extractPageTexts returns the text of every page. A page without text has an
// empty string. A PDF with defects is accepted as long as MuPDF can read it.
func extractPageTexts(ctx context.Context, path string) ([]string, error) {
	// The structured formats split a line at every font change, which breaks
	// words with a ligature. Plain text keeps the line. It ends a page with a
	// form feed on its own line and separates blocks with an empty line.
	output, err := runMuPDF(ctx, "-F", "txt", "-o", "-", path)
	if err != nil {
		if output == nil {
			return nil, err
		}
		slog.WarnContext(ctx, "PDF has defects, using its readable content", "error", err)
	}
	var pageTexts []string
	var page strings.Builder
	for line := range strings.Lines(string(output)) {
		switch line {
		case "\f\n":
			pageTexts = append(pageTexts, page.String())
			page.Reset()
		case "\n":
		default:
			page.WriteString(line)
		}
	}
	return pageTexts, nil
}

// runMuPDF runs "mutool draw". It returns the output together with the error if
// MuPDF has skipped a broken part, such as a missing resource, but still has
// drawn every page. Common PDF viewers show such files without a warning, so
// instructors do not notice them. If the output is nil, the PDF cannot be used.
func runMuPDF(ctx context.Context, arguments ...string) ([]byte, error) {
	output, err := job.RunCommand(ctx, "mutool", append([]string{"draw", "-q"}, arguments...)...)
	var exitError *exec.ExitError
	if err != nil && (!errors.As(err, &exitError) || exitError.ExitCode() != 1 || len(output) == 0 || strings.Contains(err.Error(), "cannot draw")) {
		return nil, err
	}
	return output, err
}

// renderPage returns a page as a JPEG in Base64. The first page is 1.
func renderPage(ctx context.Context, path string, page int) (string, error) {
	// Slides fit into the size limit at 360 dpi. A poster would need gigabytes.
	pngData, err := runMuPDF(ctx, "-F", "png", "-r", "360", "-w", "10000", "-h", "10000", "-o", "-", path, strconv.Itoa(page))
	if pngData == nil {
		return "", err
	}
	image, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return "", err
	}
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image, &jpeg.Options{Quality: 95}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(jpegData.Bytes()), nil
}
