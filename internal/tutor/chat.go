package tutor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

type chatRun struct {
	run
	dto      api.ChatPipelineExecutionDTO
	material materialTools
	view     lectureView
	switchTo *suggestedContext
	quiz     []quizQuestion
	quizSet  bool
	activity activityTracker
}

type suggestedContext struct {
	Mode     api.IrisChatMode `json:"mode"`
	EntityID int              `json:"entityId"`
}

func (s *Service) Chat(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, cb callback.Reporter) (callback.Fields, error) {
	c := chatRun{
		run: run{svc: s, reporter: cb, settings: dto.Settings},
		dto: dto, view: parseLectureView(api.Value(dto.Context)), activity: activityTracker{reporter: cb},
	}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: c.role("chat_pipeline", "chat"), PipelineID: chatBilling(dto.ChatMode), Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the chat pipeline."
	model, err := s.models.Resolve(req.Role)
	if err != nil {
		return c.failed(ctx, failureMessage, err)
	}

	visible := historyWithoutSummaries(api.Value(dto.ChatHistory))
	history := recentHistory(visible)
	var summary string
	var budget *toolOutputBudget
	if model.MaxInputTokens > 0 {
		summary, history = splitHistory(api.Value(dto.ChatHistory))
		history = fitHistory(history, model.MaxInputTokens)
		budget = &toolOutputBudget{maxResult: model.MaxInputTokens / 10, remaining: model.MaxInputTokens / 4}
	}
	history = filterHistory(history)

	c.material = materialTools{run: &c.run, scope: c.lectureScope, citations: search.NewCitationRegistry(true)}
	positions := c.prepareMaterial(ctx)
	system := c.systemPrompt()
	req.Messages = promptHistory(system, summary, history, c.turnPrompt(event, positions), true)
	tools := c.chatTools(visible)
	if dto.ChatMode != api.PROGRAMMINGEXERCISECHAT && api.Value(dto.Settings.StreamResponse) {
		req.OnDelta = func(delta string) {
			// The guide checks answers about a programming exercise first.
			if c.effectiveMode() != api.PROGRAMMINGEXERCISECHAT {
				cb.Delta(delta, chatDraft)
			}
		}
		req.OnReset = cb.ResetDelta
	}

	narrated := map[string]bool{}
	narrate := func(text string) {
		text = strings.TrimSpace(search.StripSourceMarkers(text))
		if text == "" || narrated[text] {
			return
		}
		narrated[text] = true
		cb.Update(callback.Fields{"result": text, "final": false, "messageActivities": c.activity.nextMessageActivities()})
	}
	answer, err := c.agent(ctx, agentOptions{
		request: req, model: model, tools: tools, activity: &c.activity, budget: budget,
		narrate: narrate, observeText: c.material.citations.MarkDelivered,
	})
	if err != nil {
		fields, failure := c.failed(ctx, failureMessage, err)
		if len(c.activity.items) != 0 {
			c.activity.seq++
			fields["activitySeq"] = c.activity.seq
			fields["activities"] = c.activity.dropCommandActivities()
		}
		return fields, failure
	}

	// Compaction and the answer's post-processing do not depend on one
	// another. Take a separate copy of the usage result from the background call.
	compaction := c.startCompaction(ctx, model, answer, history, system, summary, tools)
	result := answer.final.Text
	if c.effectiveMode() == api.PROGRAMMINGEXERCISECHAT {
		result = c.guide(ctx, result)
	}
	answerLanguage := replyLanguage(result, latestUserText(history), languageTurns(visible), api.Value(dto.User.LangKey))
	result = c.addCitations(ctx, result, answerLanguage)
	forTitle := result
	result = insertQuiz(result, c.quiz, c.quizSet)

	c.activity.seq++
	fields := callback.Fields{
		"result": result, "final": true, "activities": c.activity.dropCommandActivities(),
		"activitySeq": c.activity.seq, "messageActivities": c.activity.nextMessageActivities(),
	}
	if c.switchTo != nil {
		fields["suggestedContext"] = c.switchTo
	}
	cb.Update(c.complete(fields))

	finish := callback.Fields{}
	title := c.sessionTitle(ctx, api.Value(dto.SessionTitle), history, forTitle, answerLanguage)
	if title != "" {
		finish["sessionTitle"] = title
	}
	var suggestionVariant string
	switch dto.ChatMode {
	case api.COURSECHAT:
		suggestionVariant = "course"
	case api.PROGRAMMINGEXERCISECHAT:
		suggestionVariant = "exercise"
	}
	if suggestionVariant != "" && result != "" && ctx.Err() == nil {
		suggestions := c.suggestions(ctx, suggestionVariant, visible, result, answerLanguage)
		suggestionFields := callback.Fields{"suggestions": suggestions}
		if title != "" {
			suggestionFields["sessionTitle"] = title
		}
		if cb.Update(suggestionFields) {
			delete(finish, "sessionTitle")
		} else {
			finish["suggestions"] = suggestions
		}
	}
	if compaction != nil {
		compacted := <-compaction
		c.usage = append(c.usage, compacted.tokens...)
		if compacted.summary != nil {
			finish["compaction"] = compacted.summary
		}
	}
	return c.complete(finish), ctx.Err()
}

func chatBilling(mode api.IrisChatMode) string {
	switch mode {
	case api.COURSECHAT:
		return "IRIS_CHAT_COURSE_MESSAGE"
	case api.LECTURECHAT:
		return "IRIS_CHAT_LECTURE_MESSAGE"
	case api.PROGRAMMINGEXERCISECHAT, api.TEXTEXERCISECHAT:
		return "IRIS_CHAT_EXERCISE_MESSAGE"
	default:
		return "NOT_SET"
	}
}

func (c *chatRun) prepareMaterial(ctx context.Context) []string {
	scope := c.scope(c.dto.Course.Id)
	var content search.LectureContent
	var queries guard.WaitGroup
	if len(c.view.pages)+len(c.view.timestamps) != 0 {
		queries.Go(ctx, func() {
			content, _ = c.svc.retrieval.ContextContent(ctx, scope, c.view.pages, c.view.timestamps)
		})
	}
	queries.Go(ctx, func() {
		c.material.allowLecture = c.svc.retrieval.HasLectures(ctx, scope)
		if c.material.allowLecture {
			stored, _ := c.svc.retrieval.CourseMaterialLanguage(ctx, scope)
			c.material.language = courseLanguageName(stored)
		}
	})
	queries.Go(ctx, func() { c.material.allowFAQ = c.svc.retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return c.view.buildPositions(content, c.material.citations)
}

func (c *chatRun) exerciseDetails() (id int, title, statement, language string, start, end *time.Time) {
	switch {
	case c.dto.ProgrammingExercise != nil:
		e := c.dto.ProgrammingExercise
		return e.Id, api.Value(e.Title), api.Value(e.ProblemStatement), strings.ToLower(api.Value(e.ProgrammingLanguage)),
			e.StartDate, e.EndDate
	case c.dto.TextExercise != nil:
		e := c.dto.TextExercise
		return e.Id, api.Value(e.Title), api.Value(e.ProblemStatement), "", e.StartDate, e.EndDate
	default:
		return
	}
}

func supportLevel(settings api.PipelineExecutionSettingsDTO) string {
	level := string(api.Value(settings.SupportLevel))
	if level == "" {
		return "moderate"
	}
	return level
}

func (c *chatRun) systemPrompt() string {
	id, title, statement, language, start, end := c.exerciseDetails()
	return renderPrompt("chat_system_prompt", promptData{
		"chat_mode": c.dto.ChatMode, "support_level": supportLevel(c.settings), "user_language": api.Value(c.dto.User.LangKey),
		"custom_instructions": customInstructions(api.Value(c.dto.CustomInstructions)), "course_name": api.Value(c.dto.Course.Name),
		"allow_lecture_tool": c.material.allowLecture, "allow_faq_tool": c.material.allowFAQ, "has_exercises": len(api.Value(c.dto.Course.Exercises)) != 0,
		"lecture_name": api.Value(api.Value(c.dto.Lecture).Title), "can_point_out_in_combined_view": c.material.allowLecture && c.view.combinedUnit > 0,
		"exercise_title": title, "problem_statement": statement, "programming_language": language, "exercise_id": id,
		"start_date": pythonDateTime(start), "end_date": pythonDateTime(end), "local_model": c.local(),
	})
}

func (c *chatRun) turnPrompt(event string, positions []string) string {
	id, _, _, language, _, _ := c.exerciseDetails()
	return renderPrompt("chat_turn_context", promptData{
		"chat_mode": c.dto.ChatMode, "current_date": time.Now().UTC().Format("2006-01-02 15:04:05"),
		"current_view_blocks": positions, "current_view_is_combined": c.view.combined != nil,
		"allow_lecture_tool": c.material.allowLecture, "exercise_id": id,
		"text_exercise_submission": api.Value(c.dto.TextExerciseSubmission), "programming_language": language,
		"event": event,
	})
}

func (c *chatRun) chatTools(history []api.PyrisMessage) []tool {
	tools := make([]tool, 0, 16)
	if c.material.allowLecture {
		tools = append(tools, c.material.lectureTool())
	}
	if lectures := api.Value(c.dto.Course.Lectures); len(lectures) != 0 {
		tools = append(tools, lectureListTool(lectures))
	}
	if c.material.allowLecture {
		if c.view.combinedUnit > 0 {
			tools = append(tools, c.view.pointOutTool(&c.material))
		}
		if len(c.view.blocks) != 0 {
			tools = append(tools, c.view.currentPositionTool())
		}
	}
	if c.material.allowFAQ {
		tools = append(tools, c.material.faqTool())
	}
	submission := c.dto.ProgrammingExerciseSubmission
	id, _, _, _, start, end := c.exerciseDetails()
	tools = append(tools, courseDetailsTool(c.dto.Course, false), exerciseListTool(api.Value(c.dto.Course.Exercises)),
		c.otherExerciseStatement(), c.originalExerciseTool(submissionDetailsTool(submission)))
	if id != 0 {
		tools = append(tools, c.originalExerciseTool(exerciseDetailsTool(start, end)))
	}
	tools = append(tools, c.originalExerciseTool(buildLogsTool(submission)), c.originalExerciseTool(feedbackTool(submission)))
	if submission != nil {
		repository := api.Value(submission.Repository)
		tools = append(tools, c.originalExerciseTool(repositoryTool(repository)), c.originalExerciseTool(fileLookupTool(repository, false)))
	}
	if c.dto.ProgrammingExercise == nil && c.dto.TextExercise == nil {
		tools = append(tools, c.quizTool(history))
	}
	return append(tools, c.contextSwitchTool())
}

func (c *chatRun) originalExerciseTool(t tool) tool {
	invoke := t.invoke
	t.invoke = func(ctx context.Context, args toolArguments) (any, error) {
		if c.switchTo != nil {
			_, title, _, _, _, _ := c.exerciseDetails()
			return fmt.Sprintf("Unavailable: this tool only has data of the exercise '%s', and you switched the chat context away from it in this response. "+
				"Do not present that data as data of the new context. The data of the new context is available from the student's next message on.", title), nil
		}
		return invoke(ctx, args)
	}
	return t
}

func (c *chatRun) lectureScope() search.Scope {
	scope := c.scope(c.dto.Course.Id)
	if c.switchTo != nil {
		if c.switchTo.Mode == api.LECTURECHAT {
			scope.LectureID = &c.switchTo.EntityID
		}
	} else if c.dto.Lecture != nil {
		scope.LectureID, scope.LectureUnitID = &c.dto.Lecture.Id, c.dto.LectureUnitId
	}
	return scope
}

func (c *chatRun) effectiveMode() api.IrisChatMode {
	if c.switchTo != nil {
		return c.switchTo.Mode
	}
	return c.dto.ChatMode
}

func (c *chatRun) currentEntityID() *int {
	switch c.dto.ChatMode {
	case api.COURSECHAT:
		return &c.dto.Course.Id
	case api.LECTURECHAT:
		if c.dto.Lecture != nil {
			return &c.dto.Lecture.Id
		}
	case api.PROGRAMMINGEXERCISECHAT:
		if c.dto.ProgrammingExercise != nil {
			return &c.dto.ProgrammingExercise.Id
		}
	case api.TEXTEXERCISECHAT:
		if c.dto.TextExercise != nil {
			return &c.dto.TextExercise.Id
		}
	}
	return nil
}

func (c *chatRun) exercise(id int) (api.ExerciseWithSubmissionsDTO, bool) {
	for _, exercise := range api.Value(c.dto.Course.Exercises) {
		if exercise.Id == id {
			return exercise, true
		}
	}
	return api.ExerciseWithSubmissionsDTO{}, false
}

func exerciseChatMode(exercise api.ExerciseWithSubmissionsDTO) api.IrisChatMode {
	switch exerciseType(exercise.Type) {
	case "PROGRAMMING":
		return api.PROGRAMMINGEXERCISECHAT
	case "TEXT":
		return api.TEXTEXERCISECHAT
	default:
		return ""
	}
}

func (c *chatRun) otherExerciseStatement() tool {
	const name = "get_exercise_problem_statement"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "exercise_id", kind: "integer"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			if len(api.Value(c.dto.Course.Exercises)) == 0 {
				return "No exercises available", nil
			}
			id := args.integer("exercise_id")
			exercise, ok := c.exercise(id)
			if !ok {
				return "Exercise not found", nil
			}
			text := textOr(exercise.ProblemStatement, "No problem statement provided")
			active := c.currentEntityID()
			if c.switchTo != nil {
				active = &c.switchTo.EntityID
			}
			if mode := exerciseChatMode(exercise); mode != "" &&
				(mode != c.effectiveMode() || active == nil || *active != id) {
				text += fmt.Sprintf("\n\nNote: the exercise '%s' (ID %d) is not the active context of this chat. "+
					"If the student is asking about this exercise, call `switch_chat_context` with mode %q and entity_id %d before you answer. "+
					"Do not switch if the student only mentions it in passing or compares it with the active context.",
					exercise.Title, id, mode, id)
			}
			return text, nil
		},
	}
}

func (c *chatRun) contextSwitchTool() tool {
	const name = "switch_chat_context"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "mode", kind: "string"}, {name: "entity_id", kind: "integer"}},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			mode := api.IrisChatMode(args.text("mode"))
			id := args.integer("entity_id")
			switch mode {
			case api.COURSECHAT:
				id = c.dto.Course.Id
			case api.PROGRAMMINGEXERCISECHAT, api.TEXTEXERCISECHAT:
				exercise, ok := c.exercise(id)
				if !ok {
					return fmt.Sprintf("Error: no exercise with ID %d exists in this course. Use the exercise list tool to find the correct exercise ID.", id), nil
				}
				mode = exerciseChatMode(exercise)
				if mode == "" {
					return fmt.Sprintf("Error: exercise '%s' has type '%s'. Only programming and text exercises support context switching.", exercise.Title, exercise.Type), nil
				}
			case api.LECTURECHAT:
				lectures := api.Value(c.dto.Course.Lectures)
				if len(lectures) != 0 && !slices.ContainsFunc(lectures, func(lecture api.PyrisLectureDTO) bool { return lecture.Id == id }) {
					return fmt.Sprintf("Error: no lecture with ID %d exists in this course. Use the lecture list tool to find the correct lecture ID.", id), nil
				}
			default:
				return fmt.Sprintf("Error: unknown mode '%s'. Valid modes are: COURSE_CHAT, LECTURE_CHAT, PROGRAMMING_EXERCISE_CHAT, TEXT_EXERCISE_CHAT.", mode), nil
			}
			if active := c.currentEntityID(); c.dto.ChatMode == mode && active != nil && *active == id {
				if c.switchTo != nil {
					c.switchTo = nil
					c.material.clear()
				}
				return "This context is already active. Answer the student's question without switching.", nil
			}
			target := suggestedContext{Mode: mode, EntityID: id}
			if c.switchTo == nil || *c.switchTo != target {
				c.switchTo = &target
				c.material.clear()
			}
			return fmt.Sprintf("Successfully registered the switch to context '%s' with ID %d. It is applied together with your final answer. Now answer the student's question in the new context.", mode, id), nil
		},
	}
}
