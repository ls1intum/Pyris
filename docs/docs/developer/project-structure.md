---
title: Project structure
---

# Project structure

`cmd/pyris/main.go` loads the settings, creates shared HTTP and Weaviate clients and starts the server. It warms the search classifier and starts ingestion in the background. On shutdown it stops accepting HTTP requests and gives accepted runs time to report their results.

| Directory                     | Responsibility                                                           |
| ----------------------------- | ------------------------------------------------------------------------ |
| `api`                         | Canonical OpenAPI document, embedded in the binary                       |
| `internal/api`                | Generated HTTP bindings and DTOs, validation and compatibility rules     |
| `internal/server`             | Authentication, route handlers and asynchronous dispatch                 |
| `internal/config`             | Application settings, model definitions and feature availability         |
| `internal/llm`                | Provider protocols, streaming, retries and token accounting              |
| `internal/tutor`              | Chat, tutor suggestions, autonomous replies, interventions and authoring |
| `internal/language`           | Language detection using embedded profiles                               |
| `internal/intent`             | Local inference for global search                                        |
| `internal/search`             | Course material retrieval, global answers and citations                  |
| `internal/worker`             | Artemis discovery, job claims, heartbeats and revocation                 |
| `internal/ingest`             | Media processing, indexed content, updates and census                    |
| `internal/vector`             | Weaviate schema, scoped queries and object operations                    |
| `internal/callback`           | Ordered status updates, streaming snapshots and client commands          |
| `internal/telemetry`          | Sentry, Langfuse and the model transport watchdog                        |
| `integration`                 | Isolated Python and Go comparison and database checks                    |
| `models/global_search_intent` | Offline training data, export script and classifier parameters           |
| `cmd/measure-census`          | Local benchmark for a synthetic course                                   |

The [pipeline system](./pipeline-system.md) describes the path of a request. See [testing](./testing.md) for the Docker tests and [local setup](./local-setup.md) for the development configuration.
