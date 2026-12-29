---
title: Domain models
---

# Domain models

Pyris and Artemis exchange JSON records. The request contract for Pyris is `api/openapi.json`. It includes the lecture job schema because the worker validates claims with the same rules as incoming HTTP requests.

## Contract changes

Edit the specification, then run `go generate ./internal/api`. Commit the specification and `internal/api/api.gen.go` together. The generator produces types and the Go HTTP interface. Implement any new operation on `server.Server` and cover it in the [compatibility tests](./testing.md#compatibility-tests).

Artemis pins the same document under `config/openapi/pyris.json`. Copy the file to Artemis for a coordinated update and run `./gradlew generatePyrisClient compileJava -x webapp` there. The Java client maps operations to the existing Artemis records. Verify their serialized JSON whenever a field changes.

## Execution settings

The `settings` object travels at the top level or under `execution` for authoring requests. `authenticationToken` is a secret used as the bearer credential for callbacks. `runId` is the public identifier in the callback path. Older callers omit the run ID, so a path that includes it may also contain a secret. Never log the full callback URL. The generated credential type redacts its value during JSON encoding and formatting.

`artemisBaseUrl` identifies the calling installation and supplies the callback origin. `selection`, `variant` and `supportLevel` select processing behavior. `streamResponse` allows partial snapshots for chat and global search. The [variant system](./variant-system.md) describes how roles resolve.

## Validation

`internal/api/decode.go` normalizes requests before checking them against the embedded JSON schemas. It preserves 64-bit identifiers, applies declared defaults, ignores unknown DTO properties and accepts a legacy spelling only where the schema declares `x-pyris-alias`. The wire name takes precedence when both names are present. `x-pyris-aware` marks timestamps that require a time zone.

Invalid requests return HTTP 422 with `status_code` set to `10422`, a message identifying the affected fields and `data` set to `null`. The error excludes the submitted values. An invalid or missing installation key is an authentication failure.

## Chat and history

`ChatPipelineExecutionDTO` requires a chat mode, user, course and settings. The selected mode and the data supplied by Artemis determine which [tools](./tools.md) the model can call. Tutor suggestions carry a discussion post and can omit the chat mode.

A `PyrisMessage` contains a sender and typed content. `internal/tutor/conversation` handles text, tool output, images and structured content. It accepts both JSON objects and the JSON strings sent by older clients. Session summaries, client command markers and quiz widgets are distinct from new student messages.

## Context switch markers

When the model requests a switch, Pyris validates the target and returns `suggestedContext` with the final answer. Artemis decides whether to persist it. The next request contains the updated context and history. See [viewing context](./viewing-context.md) for the separate position within a lecture.

## Status updates

Artemis owns the callback endpoints. `internal/callback` builds the matching status envelope for each pipeline. It orders updates for a run, tracks acknowledged usage and reports the terminal state. See [client commands](./client-commands.md) for synchronous actions during a chat.
