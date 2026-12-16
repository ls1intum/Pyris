package llm

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"time"
)

// Transcribe sends one bounded ffmpeg audio chunk. The ingestion pipeline
// owns splitting the recording and applying offsets across parallel chunks.
func (c *Client) Transcribe(ctx context.Context, audioPath, language, prompt string) (Transcript, error) {
	cfg := c.cfg.Transcription
	m, ok := c.cfg.Models[cfg.WhisperModel]
	if !ok || (m.Type != "openai_whisper" && m.Type != "azure_whisper") {
		return Transcript{}, errors.New("no configured Whisper model")
	}
	file, err := os.Open(audioPath)
	if err != nil {
		return Transcript{}, err
	}
	defer file.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := map[string]string{"response_format": "verbose_json", "timestamp_granularities[]": "segment"}
	if m.Type == "openai_whisper" {
		fields["model"] = m.Model
	}
	if language != "" {
		fields["language"] = language
	}
	if prompt != "" {
		fields["prompt"] = prompt
	}
	for key, value := range fields {
		if err := w.WriteField(key, value); err != nil {
			return Transcript{}, err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filepath.Base(audioPath)}))
	header.Set("Content-Type", "audio/mp3")
	part, err := w.CreatePart(header)
	if err != nil {
		return Transcript{}, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return Transcript{}, err
	}
	if err := w.Close(); err != nil {
		return Transcript{}, err
	}
	r := request{route: "audio/transcriptions", mediaType: w.FormDataContentType(), payload: buf.Bytes(), timeout: time.Duration(cfg.WhisperRequestTimeoutSeconds) * time.Second, attempts: max(cfg.WhisperMaxRetries, 1)}
	var transcript Transcript
	if err := c.post(ctx, m, r, &transcript); err != nil {
		return Transcript{}, err
	}
	if transcript.Segments == nil {
		return Transcript{}, errors.New("Whisper did not return timestamped segments")
	}
	return transcript, nil
}
