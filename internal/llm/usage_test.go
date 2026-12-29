package llm

// This file tests the computed cost.

import (
	"encoding/json"
	"math"
	"testing"
)

// TestPricing protects the bill: cached tokens have their own price, a long
// input raises all prices, a cost in another currency is not taken over, and a
// missing count gives no total.
func TestPricing(t *testing.T) {
	rate := func(v float64) *float64 { return &v }
	model := Model{InputRate: 2, OutputRate: 5, CachedInputRate: rate(.5), InputRateUSD: rate(2), OutputRateUSD: rate(5), CachedInputRateUSD: rate(.5), CacheWriteRateUSD: rate(3),
		LongContextThresholdTokens: 10, LongContextInputCostMultiplier: 2, LongContextOutputCostMultiplier: 1.5}
	for _, test := range []struct {
		raw  string
		want *float64
	}{
		{`{"prompt_tokens":10,"completion_tokens":2}`, rate(30e-6)},
		{`{"prompt_tokens":12,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":2,"cache_write_tokens":1}}`, rate((9*4 + 2*1 + 6 + 2*7.5) / 1e6)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"USD"}`, rate(2.47)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"EUR"}`, rate(15e-6)},
		{`{"input_tokens":3,"output_tokens":4,"input_tokens_details":{"cached_tokens":5}}`, nil},
		{`{"input_tokens":"3","output_tokens":4}`, nil},
		{`{"input_tokens":3}`, nil},
		{`{}`, nil},
	} {
		var parsed providerUsage
		if err := json.Unmarshal([]byte(test.raw), &parsed); err != nil {
			t.Fatal(err)
		}
		actual := parsed.usage(model, "IRIS_CHAT_COURSE_MESSAGE")
		if (test.want == nil) != (actual.TotalCostUSD == nil) || test.want != nil && math.Abs(*test.want-*actual.TotalCostUSD) > 1e-12 {
			t.Errorf("wrong USD total for %s", test.raw)
		}
	}
}
