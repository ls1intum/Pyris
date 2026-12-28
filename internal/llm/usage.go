package llm

// This file counts tokens and computes the cost of a call.

import (
	"encoding/json"
	"math"
)

// Usage is one billed call in the form that Artemis stores. The JSON names are
// part of the interface with Artemis.
type Usage struct {
	// Model is the name that the provider knows.
	Model string `json:"model"`
	// NumInputTokens contains all input, including the tokens that were read
	// from or written to the prompt cache. Do not add those again.
	NumInputTokens           int `json:"numInputTokens"`
	NumOutputTokens          int `json:"numOutputTokens"`
	NumCachedInputTokens     int `json:"numCachedInputTokens"`
	NumCacheWriteInputTokens int `json:"numCacheWriteInputTokens"`
	// InputRate, OutputRate, CachedInputRate and CacheWriteRate are the prices
	// of this call for one million tokens, after a possible step for long
	// input.
	InputRate       float64 `json:"costPerMillionInputToken"`
	OutputRate      float64 `json:"costPerMillionOutputToken"`
	CachedInputRate float64 `json:"costPerMillionCachedInputToken"`
	CacheWriteRate  float64 `json:"costPerMillionCacheWriteInputToken"`
	// TotalCostUSD is the cost of the call, or nil if it is unknown. Artemis
	// must not show an unknown cost as zero.
	TotalCostUSD *float64 `json:"totalCostUsd"`
	// PipelineID is the name under which Artemis books the cost.
	PipelineID string `json:"pipelineId"`
}

// providerUsage contains the token counts of a reply. The two APIs of OpenAI
// use different names for the same counts. All values stay raw, because a
// strange value must not make the answer unusable.
type providerUsage struct {
	Prompt        json.RawMessage `json:"prompt_tokens"`
	Completion    json.RawMessage `json:"completion_tokens"`
	PromptDetails cacheDetails    `json:"prompt_tokens_details"`
	Input         json.RawMessage `json:"input_tokens"`
	Output        json.RawMessage `json:"output_tokens"`
	InputDetails  cacheDetails    `json:"input_tokens_details"`
	// Cost is the price that some gateways report for the call. It is only used
	// if Currency is USD.
	Cost     json.RawMessage `json:"cost"`
	Currency string          `json:"cost_currency"`
}

// cacheDetails says which part of the input was read from or written to the
// prompt cache.
type cacheDetails struct {
	Read  json.RawMessage `json:"cached_tokens"`
	Write json.RawMessage `json:"cache_write_tokens"`
}

// readCounter returns a token count and whether it is valid. A missing count is
// valid only if it is optional, and is zero then.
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

// usage computes the record for Artemis. An empty pipelineID becomes "NOT_SET".
//
// The total comes from the provider if it reports one in USD. Otherwise it is
// computed from the prices in USD. It stays unknown if a count is invalid or if
// a price for used tokens is missing.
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
