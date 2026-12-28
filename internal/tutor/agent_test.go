package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/llm"
)

func TestAgentForceAnswerAndToolValidation(t *testing.T) {
	tests := []struct{ supportsChoice bool }{{true}, {false}}
	for _, tc := range tests {
		t.Run(fmt.Sprint("tool_choice=", tc.supportsChoice), func(t *testing.T) {
			var calls, invoked int
			model := scriptedModels{answer: func(_ context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
				calls++
				switch calls {
				case 1:
					return reply(req, "", llm.ToolCall{ID: "invalid", Name: "available", Arguments: `{"surprise":"invalid"}`},
						llm.ToolCall{ID: "unknown", Name: "virtual", Arguments: `{}`}), nil
				case 2:
					text := jsonText(req.Messages)
					assertContains(t, text, "unknown argument(s) for available: surprise")
					assertContains(t, text, "There is no tool named 'virtual'.")
					fallthrough
				default:
					if calls > 15 {
						if tc.supportsChoice && (req.ToolChoice != "none" || len(req.Tools) == 0) {
							t.Errorf("forced reply missing disabled tools: %+v", req)
						}
						if !tc.supportsChoice && (len(req.Tools) != 0 || !strings.Contains(jsonText(req.Messages), finalAnswerInstruction)) {
							t.Error("forced reply must omit tools when the upstream model ignores tool_choice")
						}
						return reply(req, "Final answer"), nil
					}
					return reply(req, "", llm.ToolCall{ID: fmt.Sprint(calls), Name: "available", Arguments: `{"count":"1"}`}), nil
				}
			}}
			reporter := &recordingReporter{}
			service := Service{models: model}
			r := run{svc: &service, reporter: reporter}
			tools := []tool{{
				name: "available", parameters: []toolParameter{{name: "count", kind: "integer"}},
				invoke: func(_ context.Context, args toolArguments) (any, error) {
					invoked += args.integer("count")
					return "work", nil
				},
			}}
			result, err := r.agent(context.Background(), agentOptions{
				request: llm.ChatRequest{Messages: []llm.Message{textMessage("user", "Can you help me?")}},
				model:   llm.Model{SupportsToolChoice: tc.supportsChoice}, tools: tools, activity: &activityTracker{reporter: reporter},
			})
			if err != nil || result.final.Text != "Final answer" || calls != 16 || invoked != 14 || len(r.usage) != 16 {
				t.Errorf("agent result %v, calls %d, invoked %d, usage %d, err %v", result.final.Text, calls, invoked, len(r.usage), err)
			}
			if steps := reporter.progress[1]["activities"].([]activity); len(steps) != 1 || steps[0].State != "FAILED" {
				t.Errorf("bad activity for invalid call %+v", steps)
			}
		})
	}
}

func TestSchemaKeepsDeclaredOrder(t *testing.T) {
	schema, err := json.Marshal(tool{name: "switch_chat_context", parameters: []toolParameter{
		{name: "mode", kind: "string"}, {name: "entity_id", kind: "integer", optional: true},
	}}.schema(true))
	if err != nil || !strings.Contains(string(schema),
		`"properties":{"mode":{"type":"string"},"entity_id":{"anyOf":[{"type":"integer"},{"type":"null"}]}},"required":["mode","entity_id"]`) {
		t.Errorf("%s, %v", schema, err)
	}
	if empty, err := json.Marshal(tool{name: "none"}.schema(false)); err != nil || !strings.Contains(string(empty), `"properties":{},"required":[]`) {
		t.Errorf("%s, %v", empty, err)
	}
}
