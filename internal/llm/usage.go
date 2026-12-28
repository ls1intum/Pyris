package llm

import (
	"encoding/json"
	"math"
)

// Usage matches Artemis' token accounting record. Cache reads and writes
// are included in NumInputTokens and must not be added to that total.
type Usage struct {
	Model                    string   `json:"model"`
	NumInputTokens           int      `json:"numInputTokens"`
	NumOutputTokens          int      `json:"numOutputTokens"`
	NumCachedInputTokens     int      `json:"numCachedInputTokens"`
	NumCacheWriteInputTokens int      `json:"numCacheWriteInputTokens"`
	InputRate                float64  `json:"costPerMillionInputToken"`
	OutputRate               float64  `json:"costPerMillionOutputToken"`
	CachedInputRate          float64  `json:"costPerMillionCachedInputToken"`
	CacheWriteRate           float64  `json:"costPerMillionCacheWriteInputToken"`
	TotalCostUSD             *float64 `json:"totalCostUsd"`
	PipelineID               string   `json:"pipelineId"`
}

// Missing or malformed cost metadata must not discard the answer. Parse
// optional counters separately from the required provider response.
type providerUsage struct {
	Prompt        json.RawMessage `json:"prompt_tokens"`
	Completion    json.RawMessage `json:"completion_tokens"`
	PromptDetails cacheDetails    `json:"prompt_tokens_details"`
	Input         json.RawMessage `json:"input_tokens"`
	Output        json.RawMessage `json:"output_tokens"`
	InputDetails  cacheDetails    `json:"input_tokens_details"`
	Cost          json.RawMessage `json:"cost"`
	Currency      string          `json:"cost_currency"`
}

type cacheDetails struct {
	Read  json.RawMessage `json:"cached_tokens"`
	Write json.RawMessage `json:"cache_write_tokens"`
}

func readCounter(raw json.RawMessage, optional bool) (int, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, optional
	}
	var count int
	if json.Unmarshal(raw, &count) != nil || count < 0 {
		return 0, false
	}
	return count, true
}

func (p providerUsage) usage(model Model, pipelineID string) Usage {
	if pipelineID == "" {
		pipelineID = "NOT_SET"
	}
	details := p.PromptDetails
	if len(p.Input) > 0 {
		p.Prompt, p.Completion, details = p.Input, p.Output, p.InputDetails
	}
	input, inputKnown := readCounter(p.Prompt, false)
	output, outputKnown := readCounter(p.Completion, false)
	read, readKnown := readCounter(details.Read, true)
	write, writeKnown := readCounter(details.Write, true)
	inputFactor, outputFactor := 1.0, 1.0
	if model.LongContextThresholdTokens > 0 && input > model.LongContextThresholdTokens {
		inputFactor, outputFactor = model.LongContextInputCostMultiplier, model.LongContextOutputCostMultiplier
	}
	record := Usage{Model: model.Model, PipelineID: pipelineID, NumInputTokens: input, NumOutputTokens: output,
		NumCachedInputTokens: read, NumCacheWriteInputTokens: write,
		InputRate: model.InputRate * inputFactor, OutputRate: model.OutputRate * outputFactor,
		CachedInputRate: model.InputRate * inputFactor, CacheWriteRate: model.InputRate * inputFactor}
	if model.CachedInputRate != nil {
		record.CachedInputRate = *model.CachedInputRate * inputFactor
	}
	if model.CacheWriteRate != nil {
		record.CacheWriteRate = *model.CacheWriteRate * inputFactor
	}
	var reported *float64
	if p.Currency == "USD" && json.Unmarshal(p.Cost, &reported) == nil && reported != nil && *reported >= 0 {
		record.TotalCostUSD = reported
		return record
	}
	if !inputKnown || !outputKnown || !readKnown || !writeKnown || read > input || write > input-read {
		return record
	}
	var total float64
	configured := false
	for _, charge := range []struct {
		count      int
		rate       *float64
		multiplier float64
	}{
		{input - read - write, model.InputRateUSD, inputFactor}, {read, model.CachedInputRateUSD, inputFactor}, {write, model.CacheWriteRateUSD, inputFactor}, {output, model.OutputRateUSD, outputFactor},
	} {
		if charge.rate != nil {
			configured = true
		}
		if charge.count == 0 {
			continue
		}
		if charge.rate == nil || *charge.rate < 0 {
			return record
		}
		total += float64(charge.count) * *charge.rate * charge.multiplier / 1e6
	}
	if configured && total >= 0 && !math.IsInf(total, 0) {
		record.TotalCostUSD = &total
	}
	return record
}
