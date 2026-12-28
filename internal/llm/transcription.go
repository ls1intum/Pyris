package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/telemetry"
)

type Segment struct {
	Start        float64 `json:"start"`
	End          float64 `json:"end"`
	NoSpeechProb float64 `json:"no_speech_prob"`
	Text         string  `json:"text"`
}

type Transcript struct {
	Language string    `json:"language"`
	Text     string    `json:"text"`
	Segments []Segment `json:"segments"`
}

// Transcribe sends one bounded ffmpeg audio chunk. The ingestion pipeline
// owns splitting the recording and applying offsets across parallel chunks.
func (c *Client) Transcribe(ctx context.Context, audioPath, language, prompt string) (Transcript, error) {
	settings := c.cfg.Transcription
	model, ok := c.cfg.Models[settings.WhisperModel]
	if !ok || (model.Type != "openai_whisper" && model.Type != "azure_whisper") {
		return Transcript{}, errors.New("no configured Whisper model")
	}
	file, err := os.Open(audioPath)
	if err != nil {
		return Transcript{}, err
	}
	defer file.Close()
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	fields := map[string]string{"response_format": "verbose_json", "timestamp_granularities[]": "segment"}
	if model.Type == "openai_whisper" {
		fields["model"] = model.Model
	}
	if language != "" {
		fields["language"] = language
	}
	if prompt != "" {
		fields["prompt"] = prompt
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return Transcript{}, err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filepath.Base(audioPath)}))
	header.Set("Content-Type", "audio/mp3")
	part, err := writer.CreatePart(header)
	if err != nil {
		return Transcript{}, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return Transcript{}, err
	}
	if err := writer.Close(); err != nil {
		return Transcript{}, err
	}
	attempts := max(settings.WhisperMaxRetries, 1)
	request := providerRequest{
		route: "audio/transcriptions", mediaType: writer.FormDataContentType(), payload: form.Bytes(),
		timeout: time.Duration(settings.WhisperRequestTimeoutSeconds) * time.Second, attempts: attempts, timeoutRetries: attempts,
		pauseStep: 10 * time.Second,
	}
	if model.Type == "azure_whisper" {
		// Its quota is counted per minute and is often a few requests only.
		request.pauseStep = 30 * time.Second
	}
	start := time.Now()
	var transcript Transcript
	err = c.send(ctx, model, request, func(res *http.Response) error {
		transcript = Transcript{}
		if err := json.NewDecoder(res.Body).Decode(&transcript); err != nil {
			return transientError{fmt.Errorf("invalid Whisper response: %w", err)}
		}
		return nil
	})
	telemetry.RecordCall(ctx, request.route, model.Model, start, 0, 0, err)
	if err != nil {
		return Transcript{}, err
	}
	// A silent chunk has no segments. Text without segments has no timestamps.
	if transcript.Segments == nil && strings.TrimSpace(transcript.Text) != "" {
		return Transcript{}, errors.New("Whisper did not return timestamped segments")
	}
	return transcript, nil
}
