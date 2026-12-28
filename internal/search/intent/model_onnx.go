//go:build intent_onnx && cgo

package intent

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

const maxTokens = 128

// ORT loads its shared library and allocates an environment once per process.
var runtimeMu sync.Mutex

type logisticHead struct {
	Classes      []int     `json:"classes"`
	Coefficients []float64 `json:"coefficients"`
	Intercept    float64   `json:"intercept"`
}

type poolingConfig struct {
	Mean bool `json:"pooling_mode_mean_tokens"`
}

type nativeModel struct {
	tokenizer *tokenizers.Tokenizer
	session   *ort.Session
	inputs    []ort.IOInfo
	output    string
	head      logisticHead
	meanPool  bool
}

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

func openSession(modelPath, runtimeLibrary string) (*ort.Session, error) {
	runtimeMu.Lock()
	if os.Getenv("ORT_DISABLE_TELEMETRY") == "" {
		// Native telemetry can start during initialization, before the C API
		// offers a chance to disable it.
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

func (m *nativeModel) encode(query string) (ids, mask []int64, err error) {
	// The tokenizer C interface ends its string at NUL. The pinned tokenizer
	// turns NUL and U+FFFF into the same unknown token without losing the suffix.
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

func intentForLogit(logit float64) Intent {
	if logit > 0 {
		return TriggerAI
	}
	return SkipAI
}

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

func (m *nativeModel) close() error {
	return errors.Join(m.tokenizer.Close(), m.session.Close())
}
