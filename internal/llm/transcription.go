package llm

// This file turns speech into text with Whisper.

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

// Segment is a piece of speech, usually one or two sentences. Start and End are
// seconds from the beginning of the audio file.
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// NoSpeechProb is the probability between 0 and 1 that nobody speaks.
	// Whisper invents text for silence, and this value reveals it.
	NoSpeechProb float64 `json:"no_speech_prob"`
	Text         string  `json:"text"`
}

// Transcript is the result for one audio file.
type Transcript struct {
	// Language is the language that Whisper recognized, as a name such as
	// "english" or as a code.
	Language string    `json:"language"`
	Text     string    `json:"text"`
	Segments []Segment `json:"segments"`
}

// Transcribe sends one MP3 file to the configured Whisper model. The caller has
// to split a long recording and to add the start time of each part.
//
// language is an ISO 639-1 code, or empty to let Whisper recognize it. prompt
// can contain words that help with the spelling, and can be empty.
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
	// The quota on Azure is counted per minute and often allows only a few
	// requests.
	if model.Type == "azure_whisper" {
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
	// A silent file has no segments and no text. Text without segments is
	// useless, because a citation needs the time.
	if transcript.Segments == nil && strings.TrimSpace(transcript.Text) != "" {
		return Transcript{}, errors.New("Whisper did not return timestamped segments")
	}
	return transcript, nil
}
