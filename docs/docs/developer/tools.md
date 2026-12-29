---
title: Tools
---

# Tools

A tool gives the model access to a specific operation during the [agent loop](./pipeline-system.md#the-agent-loop). Its Go definition contains a name, a description, parameters and a function bound to the current run. The model receives the schema. Pyris validates the arguments and runs the function.

## Tool catalog

| Context          | Examples                                                                                     |
| ---------------- | -------------------------------------------------------------------------------------------- |
| Course           | `get_course_details`, `get_exercise_list`, `get_lecture_list`                                |
| Exercise         | `get_exercise_problem_statement`, `get_additional_exercise_details`, `get_problem_statement` |
| Submission       | `get_submission_details`, `get_feedbacks`, `get_build_logs_analysis_tool`                    |
| Repository       | `repository_files`, `file_lookup`, `local_vs_submitted_diff`                                 |
| Course material  | `lecture_content_retrieval`, `faq_content_retrieval`                                         |
| Viewing position | `read_students_current_position`, `point_out_relevant_lecture_position`                      |
| Chat             | `switch_chat_context`, `get_last_artifact`, `generate_mcq_questions`                         |

## Availability

`chatRun.chatTools` in `internal/tutor/chat/tools.go` builds the eligible set for a chat. The run checks what Artemis supplied, whether indexed material exists and which context is active. The discussion pipelines assemble their own tools. A repository lookup can only see files supplied for this submission. A request for another exercise must never reuse the original submission.

Lecture tools check course and lecture scope. A pending context switch changes the scope used for subsequent retrieval. When a [client command](./client-commands.md) moves the student to another slide, earlier position information can become stale. See [viewing context](./viewing-context.md) for how positions are resolved.

## Creating a new tool

1. Choose a stable name and add its model-facing description to `internal/tutor/prompts/tool-descriptions.json`.
2. Build the tool in the package that owns its data: `internal/tutor/artemistools` for data in the request, `internal/tutor/materialtools` for course content, or the package of the pipeline if no other pipeline uses the tool. Describe its arguments with `agent.Parameter` and capture only data that the caller may access.
3. Add it to the appropriate tool list. Check the target against the current scope again when executing the call.
4. If Artemis should show a live activity, choose a short description that reveals no private arguments or model reasoning.
5. Test the schema, an allowed call, an unavailable tool, invalid arguments and a denied target. For retrieved content, verify that [citations](./citations.md) refer only to material the model received.
