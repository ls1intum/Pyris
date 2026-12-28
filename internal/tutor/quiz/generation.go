package quiz

// This file asks a model for questions.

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

// MaxQuestions is the largest number of questions in one answer.
const MaxQuestions = 10

// Generator writes questions for one call of the tool.
type Generator struct {
	// Run provides the model and records the usage.
	Run *agent.Run
	// Language is the English name of the language of the questions.
	Language string
	// Conversation contains the last messages, so that a request such as "more
	// of these" is understood. It can be empty.
	Conversation string
	// Material is the text of the slides from which the questions are made. It
	// can be empty.
	Material string
}

// request returns a request with the settings for quizzes.
func (g Generator) request(prompt string) llm.ChatRequest {
	return llm.ChatRequest{
		Role: g.Run.VariantRole("mcq_generation_pipeline", "default", "chat"), PipelineID: "IRIS_MCQ_GENERATION_PIPELINE",
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.7),
	}
}

// generatedQuestion is the result of one request. The usage is also valid with
// an error.
type generatedQuestion struct {
	question conversation.QuizQuestion
	usage    []llm.Usage
	err      error
}

// generate asks for one question. It does not record the usage, so it can run
// several times at once.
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

// GenerateOne returns one question. command is the wish of the student in the
// words of the chat model.
func (g Generator) GenerateOne(ctx context.Context, command string) (conversation.QuizQuestion, error) {
	result := g.generate(ctx, command)
	g.Run.Usage = append(g.Run.Usage, result.usage...)
	return result.question, result.err
}

// GenerateSeveral returns up to count questions. The result can be shorter,
// because a question in a wrong form is dropped.
//
// The model names different topics first, so that the questions do not repeat
// each other. A question for each topic is then written at the same time, and
// what is still missing is requested one by one.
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

// parseSubtopics returns the first list of strings in the answer.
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

// generateOneByOne is used if the model has named no topics. Each request
// contains the questions so far.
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
