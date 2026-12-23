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
	CachedRate               float64  `json:"costPerMillionCachedInputToken"`
	WriteRate                float64  `json:"costPerMillionCacheWriteInputToken"`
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

func counter(raw json.RawMessage, optional bool) (int, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, optional
	}
	var n int
	if json.Unmarshal(raw, &n) != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (p providerUsage) usage(m Model, pipelineID string) Usage {
	if pipelineID == "" {
		pipelineID = "NOT_SET"
	}
	details := p.PromptDetails
	if len(p.Input) > 0 {
		p.Prompt, p.Completion, details = p.Input, p.Output, p.InputDetails
	}
	input, ok1 := counter(p.Prompt, false)
	output, ok2 := counter(p.Completion, false)
	read, ok3 := counter(details.Read, true)
	write, ok4 := counter(details.Write, true)
	inFactor, outFactor := 1.0, 1.0
	if m.LongContextThresholdTokens > 0 && input > m.LongContextThresholdTokens {
		inFactor, outFactor = m.LongContextInputCostMultiplier, m.LongContextOutputCostMultiplier
	}
	u := Usage{Model: m.Model, PipelineID: pipelineID, NumInputTokens: input, NumOutputTokens: output,
		NumCachedInputTokens: read, NumCacheWriteInputTokens: write,
		InputRate: m.InputRate * inFactor, OutputRate: m.OutputRate * outFactor,
		CachedRate: m.InputRate * inFactor, WriteRate: m.InputRate * inFactor}
	if m.CachedRate != nil {
		u.CachedRate = *m.CachedRate * inFactor
	}
	if m.WriteRate != nil {
		u.WriteRate = *m.WriteRate * inFactor
	}
	var reported *float64
	if p.Currency == "USD" && json.Unmarshal(p.Cost, &reported) == nil && reported != nil && *reported >= 0 {
		u.TotalCostUSD = reported
		return u
	}
	if !ok1 || !ok2 || !ok3 || !ok4 || read > input || write > input-read {
		return u
	}
	var total float64
	configured := false
	for _, charge := range []struct {
		count      int
		rate       *float64
		multiplier float64
	}{
		{input - read - write, m.InputUSD, inFactor}, {read, m.CachedUSD, inFactor}, {write, m.WriteUSD, inFactor}, {output, m.OutputUSD, outFactor},
	} {
		if charge.rate != nil {
			configured = true
		}
		if charge.count == 0 {
			continue
		}
		if charge.rate == nil || *charge.rate < 0 {
			return u
		}
		total += float64(charge.count) * *charge.rate * charge.multiplier / 1e6
	}
	if configured && total >= 0 && !math.IsInf(total, 0) {
		u.TotalCostUSD = &total
	}
	return u
}
