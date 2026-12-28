//go:build intent_onnx && cgo

package intent

// This file runs the encoder with ONNX Runtime and applies the regression. It
// must give the same result as the Python code that trained the model.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/daulet/tokenizers"
	ort "github.com/microsoft/onnxruntime/go/onnxruntime"
)

// maxTokens is the length to which a query is cut.
const maxTokens = 128

// runtimeMu protects the start of ONNX Runtime, which exists once per process.
var runtimeMu sync.Mutex

// logisticHead is the trained regression from model_head.json.
type logisticHead struct {
	// Classes must be 0 and 1, where 1 means [TriggerAI].
	Classes []int `json:"classes"`
	// Coefficients has one weight for each number of the embedding.
	Coefficients []float64 `json:"coefficients"`
	Intercept    float64   `json:"intercept"`
}

// poolingConfig says how the vectors of the tokens become one vector.
type poolingConfig struct {
	// Mean takes the average of all tokens. Otherwise the first token stands
	// for the whole query.
	Mean bool `json:"pooling_mode_mean_tokens"`
}

// nativeModel is the loaded encoder with its tokenizer and regression. ONNX
// Runtime allows parallel queries.
type nativeModel struct {
	tokenizer *tokenizers.Tokenizer
	session   *ort.Session
	inputs    []ort.IOInfo
	// output is the name of the output with the vectors of the tokens.
	output   string
	head     logisticHead
	meanPool bool
}

// openModel loads all files from modelDir. The caller must close the model.
func openModel(modelDir, runtimeLibrary string) (model, error) {
	modelPath, err := findONNXFile(modelDir)
	if err != nil {
		return nil, err
	}
	var head logisticHead
	if err := readJSON(filepath.Join(modelDir, "model_head.json"), &head); err != nil {
		return nil, err
	}
	if len(head.Coefficients) == 0 || len(head.Classes) != 2 || head.Classes[0] != 0 || head.Classes[1] != 1 {
		return nil, errors.New("invalid intent classification head")
	}
	pooling := poolingConfig{Mean: true}
	if err := readJSON(filepath.Join(modelDir, "pooling_config.json"), &pooling); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(modelDir, "tokenizer.json"))
	if err != nil {
		return nil, err
	}
	tokenizer, err := tokenizers.FromBytesWithTruncation(data, maxTokens, tokenizers.TruncationDirectionRight)
	if err != nil {
		return nil, fmt.Errorf("open intent tokenizer: %w", err)
	}
	session, err := openSession(modelPath, runtimeLibrary)
	if err != nil {
		_ = tokenizer.Close()
		return nil, err
	}
	outputs := session.Outputs()
	if len(outputs) == 0 {
		_ = tokenizer.Close()
		_ = session.Close()
		return nil, errors.New("intent model has no embedding output")
	}
	return &nativeModel{
		tokenizer: tokenizer,
		session:   session,
		inputs:    session.Inputs(),
		output:    outputs[0].Name,
		head:      head,
		meanPool:  pooling.Mean,
	}, nil
}

// findONNXFile returns the encoder in dir. It prefers a quantized one, which is
// smaller and faster.
func findONNXFile(dir string) (string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var first string
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || filepath.Ext(name) != ".onnx" {
			continue
		}
		if strings.Contains(name, "quantized") {
			return filepath.Join(dir, name), nil
		}
		if first == "" {
			first = name
		}
	}
	if first == "" {
		return "", fmt.Errorf("no intent ONNX model found in %s", dir)
	}
	return filepath.Join(dir, first), nil
}

// readJSON reads a file into target.
func readJSON(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// openSession starts ONNX Runtime if necessary and loads the encoder.
// runtimeLibrary is empty for the default library of the system.
func openSession(modelPath, runtimeLibrary string) (*ort.Session, error) {
	runtimeMu.Lock()
	if os.Getenv("ORT_DISABLE_TELEMETRY") == "" {
		// Telemetry can start with the library, before there is a function to
		// disable it.
		_ = os.Setenv("ORT_DISABLE_TELEMETRY", "1")
	}
	if runtimeLibrary != "" {
		ort.SetSharedLibraryPath(runtimeLibrary)
	}
	err := ort.Init()
	if err == nil {
		err = ort.DisableTelemetry()
	}
	runtimeMu.Unlock()
	if err != nil {
		return nil, err
	}
	options, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer options.Close()
	if err := options.SetIntraOpNumThreads(4); err != nil {
		return nil, err
	}
	if err := options.SetGraphOptimizationLevel(ort.GraphOptimizationLevelAll); err != nil {
		return nil, err
	}
	return ort.NewSession(modelPath, options)
}

// encode returns the token IDs of a query and a mask that is 1 for each token.
func (m *nativeModel) encode(query string) (ids, mask []int64, err error) {
	// The interface of the tokenizer ends a text at a zero byte. This tokenizer
	// treats both characters as the same unknown token, so nothing is lost.
	query = strings.ReplaceAll(query, "\x00", "\uffff")
	encoded, err := m.tokenizer.EncodeWithOptionsErr(query, true, tokenizers.WithReturnAttentionMask())
	if err != nil {
		return nil, nil, err
	}
	if len(encoded.IDs) == 0 || len(encoded.AttentionMask) != len(encoded.IDs) {
		return nil, nil, errors.New("intent tokenizer returned an invalid encoding")
	}
	ids = make([]int64, len(encoded.IDs))
	mask = make([]int64, len(encoded.IDs))
	for i := range ids {
		ids[i] = int64(encoded.IDs[i])
		mask[i] = int64(encoded.AttentionMask[i])
	}
	return ids, mask, nil
}

// classify implements [model].
func (m *nativeModel) classify(ctx context.Context, query string) (Intent, error) {
	ids, mask, err := m.encode(query)
	if err != nil {
		return "", err
	}
	logit, err := m.logit(ctx, ids, mask)
	if err != nil {
		return "", err
	}
	return intentForLogit(logit), nil
}

// intentForLogit returns the intent for the result of the regression. Zero is
// the border, which is a probability of one half.
func intentForLogit(logit float64) Intent {
	if logit > 0 {
		return TriggerAI
	}
	return SkipAI
}

// logit runs the encoder and the regression. A positive result means
// [TriggerAI].
func (m *nativeModel) logit(ctx context.Context, ids, mask []int64) (float64, error) {
	inputs := make(map[string]*ort.Tensor, len(m.inputs))
	for _, input := range m.inputs {
		var values []int64
		switch input.Name {
		case "input_ids":
			values = ids
		case "attention_mask":
			values = mask
		case "token_type_ids":
			// A single search query is always assigned to segment zero.
			values = make([]int64, len(ids))
		default:
			return 0, fmt.Errorf("unexpected intent model input %q", input.Name)
		}
		tensor, err := ort.CreateTensor([]int64{1, int64(len(ids))}, values)
		if err != nil {
			return 0, err
		}
		defer tensor.Close()
		inputs[input.Name] = tensor
	}
	outputs, err := m.session.Run(ctx, inputs, []string{m.output})
	if err != nil {
		return 0, err
	}
	output := outputs[m.output]
	defer output.Close()
	embeddings, err := ort.TensorData[float32](output)
	if err != nil {
		return 0, err
	}
	width := len(m.head.Coefficients)
	shape := output.Shape()
	if len(shape) != 3 || shape[0] != 1 || shape[1] != int64(len(ids)) || shape[2] != int64(width) {
		return 0, fmt.Errorf("unexpected intent embedding shape %v", shape)
	}
	pooled := embeddings[:width]
	if m.meanPool {
		pooled = meanPool(embeddings, mask, width)
	}
	logit := m.head.Intercept
	for i, value := range pooled {
		logit += float64(value) * m.head.Coefficients[i]
	}
	return logit, nil
}

// meanPool returns the average of the token vectors that the mask selects.
// width is the length of a vector.
func meanPool(embeddings []float32, mask []int64, width int) []float32 {
	pooled := make([]float32, width)
	var count int64
	for i, visible := range mask {
		if visible == 0 {
			continue
		}
		count++
		for j, value := range embeddings[i*width : (i+1)*width] {
			pooled[j] += value
		}
	}
	if count > 0 {
		for i := range pooled {
			pooled[i] /= float32(count)
		}
	}
	return pooled
}

// close implements [model].
func (m *nativeModel) close() error {
	return errors.Join(m.tokenizer.Close(), m.session.Close())
}
