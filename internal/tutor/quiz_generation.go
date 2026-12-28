package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
)

const maxQuizQuestions = 10

func (c *chatRun) quizRequest(prompt string) llm.ChatRequest {
	return llm.ChatRequest{
		Role: c.sideRole("mcq_generation_pipeline", "default", "chat"), PipelineID: "IRIS_MCQ_GENERATION_PIPELINE",
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.7),
	}
}

type questionResult struct {
	question quizQuestion
	usage    []llm.Usage
	err      error
}

func (c *chatRun) generateQuestion(ctx context.Context, command, language, history, material string) questionResult {
	prompt := renderPrompt("mcq_generation_prompt", promptData{
		"command": command, "language": language, "chat_history_text": history, "lecture_content": material,
	})
	result, err := c.svc.models.Chat(ctx, c.quizRequest(prompt))
	out := questionResult{usage: result.Usage, err: err}
	if err == nil {
		if out.question, out.err = parseQuizQuestion(result.Text); out.err != nil {
			slog.WarnContext(ctx, "Generated quiz question is unusable", "error", out.err)
		}
	}
	return out
}

func (c *chatRun) generateQuestions(ctx context.Context, command string, count int, language, history, material string) []quizQuestion {
	prompt := fmt.Sprintf("You are a teaching assistant preparing quiz questions.\nStudent request: \"%s\"\n", command)
	if history != "" {
		prompt += "\nConversation context:\n" + history + "\n"
	}
	if material != "" {
		prompt += "\nLecture material (subtopics MUST come from this material):\n" + material + "\n"
	}
	from := ""
	if material != "" {
		from = "from the lecture material above "
	}
	prompt += fmt.Sprintf("\nGenerate exactly %d distinct subtopics or aspects %sthat would each make a good multiple-choice question. "+
		"Each subtopic should test a different concept or fact.\nRespond with ONLY a JSON array of short strings, nothing else. "+
		"Example: [\"definition of X\", \"difference between X and Y\", \"application of Z\"]\n", count, from)
	topics, err := c.chat(ctx, c.quizRequest(prompt))
	if err != nil && ctx.Err() != nil {
		return nil
	}
	var subtopics []string
	if err == nil {
		scanJSON(topics.Text, func(value json.RawMessage) bool {
			var raw []json.RawMessage
			if value[0] != '[' || json.Unmarshal(value, &raw) != nil || len(raw) == 0 {
				return false
			}
			topics := make([]string, len(raw))
			for i, entry := range raw {
				if entry[0] != '"' || json.Unmarshal(entry, &topics[i]) != nil {
					return false
				}
			}
			subtopics = topics
			return true
		})
	}
	questions := make([]quizQuestion, 0, count)
	if len(subtopics) == 0 {
		return c.generateSequential(ctx, command, count, language, history, material)
	}

	for len(subtopics) < count {
		subtopics = append(subtopics, fmt.Sprintf("another aspect of the topic (question %d)", len(subtopics)+1))
	}
	var workers guard.WaitGroup
	results := make([]questionResult, count)
	for i, topic := range subtopics[:count] {
		results[i].err = errors.New("question was not generated")
		workers.Go(ctx, func() {
			instruction := "Generate exactly 1 multiple-choice question about: " + topic +
				"\nUse the single MCQ format (type: mcq), NOT mcq-set.\nTopic context: " + command
			results[i] = c.generateQuestion(ctx, instruction, language, history, material)
		})
	}
	workers.Wait()
	for _, result := range results {
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			questions = append(questions, result.question)
		}
	}
	for range count - len(questions) {
		if ctx.Err() != nil {
			break
		}
		result := c.generateQuestion(ctx, command+"\n\nGenerate exactly 1 question.", language, history, material)
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			questions = append(questions, result.question)
		}
	}
	return questions
}

func (c *chatRun) generateSequential(ctx context.Context, command string, count int, language, history, material string) []quizQuestion {
	var generated []quizQuestion
	for i := 1; i <= count && ctx.Err() == nil; i++ {
		instruction := fmt.Sprintf("%s\n\nGenerate exactly 1 question (question %d of %d). Cover a different aspect or subtopic than previous questions.",
			command, i, count)
		if len(generated) > 0 {
			instruction += "\n\nQuestions already generated (do NOT repeat these):"
			for _, q := range generated {
				instruction += "\n- " + api.Value(q.Question)
			}
		}
		result := c.generateQuestion(ctx, instruction, language, history, material)
		c.usage = append(c.usage, result.usage...)
		if result.err == nil {
			generated = append(generated, result.question)
		}
	}
	return generated
}
