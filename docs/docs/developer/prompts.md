---
title: Prompts
---

# Prompts

## Prompt location

Pyris embeds prompts at build time. Rebuild the binary or Docker image after editing them.

| Purpose                                                | Location                                        |
| ------------------------------------------------------ | ----------------------------------------------- |
| Chat, discussion, authoring, quizzes and interventions | `internal/tutor/prompts/*.gotmpl`               |
| Tool descriptions                                      | `internal/tutor/prompts/tool-descriptions.json` |
| Global search answers and navigation                   | `internal/search/prompts/*.txt`                 |
| Slide interpretation and summaries                     | `internal/ingest/prompts.go`                    |

## Chat templates

`internal/tutor/prompts.go` parses the Go `text/template` files once. Each render receives the fields assembled by its caller. An absent key is a programming error. When adding a field, update the caller and the rendering tests together.

The chat system prompt carries the course, support level, constraints and available tools. The history follows it. The per-turn prompt adds the current exercise or [viewing context](./viewing-context.md), including information that can change between requests. Keep stable text together so providers can reuse a cached prefix.

The answer may include source markers, a quiz or a proposed context switch. The caller interprets them before delivery. Coordinate any change to marker syntax with [citations](./citations.md) and Artemis.

## Testing a prompt

Run `go test ./internal/tutor` for the rendering, language and response fixtures. When changing a template deliberately, review the rendered text for each affected mode and locale. Include missing optional data, special characters and long course instructions. Keep real student submissions and provider credentials out of fixtures.
