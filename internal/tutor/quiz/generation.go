package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

const MaxQuestions = 10

// quizGenerator writes questions for one tool call of a chat answer.
type Generator struct {
	Run          *agent.Run
	Language     string
	Conversation string
	Material     string
}

func (g Generator) request(prompt string) llm.ChatRequest {
	return llm.ChatRequest{
		Role: g.Run.VariantRole("mcq_generation_pipeline", "default", "chat"), PipelineID: "IRIS_MCQ_GENERATION_PIPELINE",
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.7),
	}
}

type generatedQuestion struct {
	question conversation.QuizQuestion
	usage    []llm.Usage
	err      error
}

func (g Generator) generate(ctx context.Context, command string) generatedQuestion {
	prompt := prompts.Render("mcq_generation_prompt", prompts.Data{
		"command": command, "language": g.Language, "chat_history_text": g.Conversation, "lecture_content": g.Material,
	})
	result, err := g.Run.Clients.Models.Chat(ctx, g.request(prompt))
	generated := generatedQuestion{usage: result.Usage, err: err}
	if err == nil {
		if generated.question, generated.err = parseQuestion(result.Text); generated.err != nil {
			slog.WarnContext(ctx, "Generated quiz question is unusable", "error", generated.err)
		}
	}
	return generated
}

func (g Generator) GenerateOne(ctx context.Context, command string) (conversation.QuizQuestion, error) {
	result := g.generate(ctx, command)
	g.Run.Usage = append(g.Run.Usage, result.usage...)
	return result.question, result.err
}

func (g Generator) GenerateSeveral(ctx context.Context, command string, count int) []conversation.QuizQuestion {
	prompt := fmt.Sprintf("You are a teaching assistant preparing quiz questions.\nStudent request: \"%s\"\n", command)
	if g.Conversation != "" {
		prompt += "\nConversation context:\n" + g.Conversation + "\n"
	}
	if g.Material != "" {
		prompt += "\nLecture material (subtopics MUST come from this material):\n" + g.Material + "\n"
	}
	source := ""
	if g.Material != "" {
		source = "from the lecture material above "
	}
	prompt += fmt.Sprintf("\nGenerate exactly %d distinct subtopics or aspects %sthat would each make a good multiple-choice question. "+
		"Each subtopic should test a different concept or fact.\nRespond with ONLY a JSON array of short strings, nothing else. "+
		"Example: [\"definition of X\", \"difference between X and Y\", \"application of Z\"]\n", count, source)
	response, err := g.Run.Chat(ctx, g.request(prompt))
	if err != nil && ctx.Err() != nil {
		return nil
	}
	var subtopics []string
	if err == nil {
		subtopics = parseSubtopics(response.Text)
	}
	questions := make([]conversation.QuizQuestion, 0, count)
	if len(subtopics) == 0 {
		return g.generateOneByOne(ctx, command, count)
	}

	for len(subtopics) < count {
		subtopics = append(subtopics, fmt.Sprintf("another aspect of the topic (question %d)", len(subtopics)+1))
	}
	var workers guard.WaitGroup
	results := make([]generatedQuestion, count)
	for i, topic := range subtopics[:count] {
		results[i].err = errors.New("question was not generated")
		workers.Go(ctx, func() {
			instruction := "Generate exactly 1 multiple-choice question about: " + topic +
				"\nUse the single MCQ format (type: mcq), NOT mcq-set.\nTopic context: " + command
			results[i] = g.generate(ctx, instruction)
		})
	}
	workers.Wait()
	for _, result := range results {
		g.Run.Usage = append(g.Run.Usage, result.usage...)
		if result.err == nil {
			questions = append(questions, result.question)
		}
	}
	for range count - len(questions) {
		if ctx.Err() != nil {
			break
		}
		if question, err := g.GenerateOne(ctx, command+"\n\nGenerate exactly 1 question."); err == nil {
			questions = append(questions, question)
		}
	}
	return questions
}

func parseSubtopics(text string) []string {
	var subtopics []string
	modeltext.ScanJSON(text, func(value json.RawMessage) bool {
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
	return subtopics
}

func (g Generator) generateOneByOne(ctx context.Context, command string, count int) []conversation.QuizQuestion {
	var generated []conversation.QuizQuestion
	for i := 1; i <= count && ctx.Err() == nil; i++ {
		instruction := fmt.Sprintf("%s\n\nGenerate exactly 1 question (question %d of %d). Cover a different aspect or subtopic than previous questions.",
			command, i, count)
		if len(generated) > 0 {
			instruction += "\n\nQuestions already generated (do NOT repeat these):"
			for _, previous := range generated {
				instruction += "\n- " + api.Value(previous.Question)
			}
		}
		if question, err := g.GenerateOne(ctx, instruction); err == nil {
			generated = append(generated, question)
		}
	}
	return generated
}
