---
title: Pipeline system
---

# Pipeline system

Artemis sends a typed request to Pyris, keeps the job and receives updates on its internal API. The [OpenAPI contract](./domain-models.md) describes the requests Pyris accepts. The HTTP handler checks the installation key, validates the body and resolves the requested variant before it accepts an asynchronous run.

## Externally triggered pipelines

| Request                                          | Implementation                                                    |
| ------------------------------------------------ | ----------------------------------------------------------------- |
| Chat                                             | `internal/tutor/chat`                                             |
| Tutor suggestion and autonomous tutor            | `internal/tutor/discussion`                                       |
| Struggle intervention                            | `internal/tutor/struggle`                                         |
| Competencies, rewriting and inconsistency checks | `internal/tutor/authoring`                                        |
| Global search answer                             | `internal/search/global_search.go`                                |
| Lecture and FAQ content                          | `internal/ingest` and the [ingestion worker](./ingestion-jobs.md) |

Artemis receives HTTP 202 after admission. The run has its own context so closing the incoming connection does not cancel it. The callback sender serializes progress updates and reports `FINISHED` or `FAILED`. A revoked lecture lease stops the run and its callbacks. Search results, census data and ingestion states return directly in the HTTP response.

### Chat modes

All chat modes use `POST /api/v1/pipelines/chat/run`. The mode is `COURSE_CHAT`, `LECTURE_CHAT`, `PROGRAMMING_EXERCISE_CHAT` or `TEXT_EXERCISE_CHAT`. Artemis can also supply an `event` query parameter. The first draft of a programming exercise answer is not streamed. The exercise guide checks it and can write a new version, which can be streamed. The student gets the first draft if the guide accepts it or if the check fails.

### The agent loop

The loop is `Run.RunTools` in `internal/tutor/agent`. The run builds messages from the [prompts](./prompts.md), history and current context. It exposes only the [tools](./tools.md) available for that request. Each model reply either supplies the answer or asks for tools. The loop records the assistant message, validates each call and sends its result back to the model. After fifteen tool rounds it requests an answer without tools.

When streaming is enabled, the sender coalesces partial text and sends numbered snapshots. After the answer is available, chat can still produce a session title, follow-up suggestions or a summary for a later turn. A final chat message and a terminal run state therefore have different meanings. Model usage already acknowledged by Artemis is excluded from subsequent updates.

### Structured outputs

Use `ResponseFormat` in `internal/tutor/modeltext` for a structured chat request and check the response before using it. For models with `supports_structured_output: false`, the provider adapter includes the schema in the prompt and requests a JSON object. Tool argument validation also runs locally.

### Context switching

`switch_chat_context` checks the new target against the request. Retrieval follows the pending scope during the run. The answer can carry a `suggestedContext` for Artemis to apply. A student's current slide or video position is a separate [viewing context](./viewing-context.md).

### Retries

The HTTP adapter handles transient failures and provider retry delays. It keeps usage returned by billed attempts and resets partial output before retrying. Canceled requests stop retrying. The [ingestion pipeline](./ingestion-reliability.md) also verifies stored objects before removing an older generation.

## Creating a new pipeline

1. Define the operation and its request and response schemas in `api/openapi.json`. Regenerate the bindings.
2. Add the feature, variants and role dependencies in `internal/config/pipelines.go`. Update the example YAML for any new roles.
3. Implement the operation in the relevant package. See [project structure](./project-structure.md). Pass the context to every external call and return usage on both success and failure.
4. Connect it to the generated interface in `internal/server`. For an asynchronous run, agree on the callback shape with Artemis, then use the shared sender.
5. Test admission, output, failure and cancellation. Verify a complete request and callback against Artemis. See [testing](./testing.md).
