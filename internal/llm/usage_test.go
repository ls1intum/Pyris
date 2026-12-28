package llm

import (
	"encoding/json"
	"math"
	"testing"
)

func TestPricing(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	m := Model{InputRate: 2, OutputRate: 5, CachedRate: ptr(.5), InputUSD: ptr(2), OutputUSD: ptr(5), CachedUSD: ptr(.5), WriteUSD: ptr(3),
		LongContextThresholdTokens: 10, LongContextInputCostMultiplier: 2, LongContextOutputCostMultiplier: 1.5}
	for _, test := range []struct {
		raw  string
		want *float64
	}{
		{`{"prompt_tokens":10,"completion_tokens":2}`, ptr(30e-6)},
		{`{"prompt_tokens":12,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":2,"cache_write_tokens":1}}`, ptr((9*4 + 2*1 + 6 + 2*7.5) / 1e6)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"USD"}`, ptr(2.47)},
		{`{"input_tokens":5,"output_tokens":1,"cost":2.47,"cost_currency":"EUR"}`, ptr(15e-6)},
		{`{"input_tokens":3,"output_tokens":4,"input_tokens_details":{"cached_tokens":5}}`, nil},
		{`{"input_tokens":"3","output_tokens":4}`, nil},
		{`{"input_tokens":3}`, nil},
		{`{}`, nil},
	} {
		var p providerUsage
		if err := json.Unmarshal([]byte(test.raw), &p); err != nil {
			t.Fatal(err)
		}
		actual := p.usage(m, "IRIS_CHAT_COURSE_MESSAGE")
		if (test.want == nil) != (actual.TotalCostUSD == nil) || test.want != nil && math.Abs(*test.want-*actual.TotalCostUSD) > 1e-12 {
			t.Errorf("wrong USD total for %s", test.raw)
		}
	}
}
