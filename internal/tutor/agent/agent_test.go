package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/tutortest"
)

func TestAgentForceAnswerAndToolValidation(t *testing.T) {
	tests := []struct{ supportsChoice bool }{{true}, {false}}
	for _, tc := range tests {
		t.Run(fmt.Sprint("tool_choice=", tc.supportsChoice), func(t *testing.T) {
			var calls, invoked int
			model := tutortest.Models{OnChat: func(_ context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
				calls++
				switch calls {
				case 1:
					return tutortest.Reply(request, "", llm.ToolCall{ID: "invalid", Name: "available", Arguments: `{"surprise":"invalid"}`},
						llm.ToolCall{ID: "unknown", Name: "virtual", Arguments: `{}`}), nil
				case 2:
					text := modeltext.JSON(request.Messages)
					tutortest.AssertContains(t, text, "unknown argument(s) for available: surprise")
					tutortest.AssertContains(t, text, "There is no tool named 'virtual'.")
					fallthrough
				default:
					if calls > 15 {
						if tc.supportsChoice && (request.ToolChoice != "none" || len(request.Tools) == 0) {
							t.Errorf("forced reply missing disabled tools: %+v", request)
						}
						if !tc.supportsChoice && (len(request.Tools) != 0 || !strings.Contains(modeltext.JSON(request.Messages), finalAnswerInstruction)) {
							t.Error("forced reply must omit tools when the upstream model ignores tool_choice")
						}
						return tutortest.Reply(request, "Final answer"), nil
					}
					return tutortest.Reply(request, "", llm.ToolCall{ID: fmt.Sprint(calls), Name: "available", Arguments: `{"count":"1"}`}), nil
				}
			}}
			reporter := &tutortest.Reporter{}
			service := Clients{Models: model}
			run := Run{Clients: &service, Reporter: reporter}
			tools := []Tool{{
				Name: "available", Parameters: []Parameter{{Name: "count", Type: "integer"}},
				Invoke: func(_ context.Context, arguments Arguments) (any, error) {
					invoked += arguments.Integer("count")
					return "work", nil
				},
			}}
			result, err := run.RunTools(context.Background(), Options{
				Request: llm.ChatRequest{Messages: []llm.Message{llm.TextMessage("user", "Can you help me?")}},
				Model:   llm.Model{SupportsToolChoice: tc.supportsChoice}, Tools: tools, Activity: &ActivityTracker{Reporter: reporter},
			})
			if err != nil || result.Final.Text != "Final answer" || calls != 16 || invoked != 14 || len(run.Usage) != 16 {
				t.Errorf("agent result %v, calls %d, invoked %d, usage %d, err %v", result.Final.Text, calls, invoked, len(run.Usage), err)
			}
			if activities := reporter.Frames[1]["activities"].([]Activity); len(activities) != 1 || activities[0].State != "FAILED" {
				t.Errorf("bad activity for invalid call %+v", activities)
			}
		})
	}
}

func TestSchemaKeepsDeclaredOrder(t *testing.T) {
	schema, err := json.Marshal(Tool{Name: "switch_chat_context", Parameters: []Parameter{
		{Name: "mode", Type: "string"}, {Name: "entity_id", Type: "integer", Optional: true},
	}}.schema(true))
	if err != nil || !strings.Contains(string(schema),
		`"properties":{"mode":{"type":"string"},"entity_id":{"anyOf":[{"type":"integer"},{"type":"null"}]}},"required":["mode","entity_id"]`) {
		t.Errorf("%s, %v", schema, err)
	}
	if empty, err := json.Marshal(Tool{Name: "none"}.schema(false)); err != nil || !strings.Contains(string(empty), `"properties":{},"required":[]`) {
		t.Errorf("%s, %v", empty, err)
	}
}
