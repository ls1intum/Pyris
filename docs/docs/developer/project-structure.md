---
title: Project structure
---

# Project structure

`cmd/pyris/main.go` loads the settings. `serve.go` creates shared HTTP and Weaviate clients and starts the server. It warms the search classifier and starts ingestion in the background. On shutdown it stops accepting HTTP requests and gives accepted runs time to report their results.

| Directory                     | Responsibility                                                           |
| ----------------------------- | ------------------------------------------------------------------------ |
| `api`                         | Canonical OpenAPI document, embedded in the binary                       |
| `cmd/pyris`                   | The service: configuration check, start and shutdown                     |
| `cmd/measure-census`          | Local benchmark for a synthetic course                                   |
| `internal/server`             | Authentication, route handlers and asynchronous dispatch                 |
| `internal/worker`             | Artemis discovery, job claims, heartbeats and revocation                 |
| `internal/tutor`              | Chat, tutor suggestions, autonomous replies, interventions and authoring |
| `internal/search`             | Course material retrieval and global search answers                      |
| `internal/ingest`             | Media processing, indexed content, updates and census                    |
| `internal/callback`           | Ordered status updates, streaming snapshots and client commands          |
| `internal/llm`                | Provider protocols, streaming, retries and token accounting              |
| `internal/vector`             | Weaviate schema, scoped queries and object operations                    |
| `internal/language`           | Language detection using embedded profiles                               |
| `internal/config`             | Application settings, model definitions and feature availability         |
| `internal/api`                | Generated HTTP bindings and DTOs, validation and compatibility rules     |
| `internal/telemetry`          | Logs, Sentry and Langfuse                                                |
| `internal/watchdog`           | Restart of a process whose model calls no longer return                  |
| `internal/guard`              | Parallel work in which a panic fails only its own run                    |
| `internal/pythontext`         | Text in the exact notation of Python, for stored IDs and prompts         |
| `integration`                 | Isolated Python and Go comparison and database checks                    |
| `models/global_search_intent` | Offline training data, export script and classifier parameters           |

Each package describes itself in its `doc.go`: what it is responsible for, its main types, and how a call passes through it. Read it with `go doc ./internal/search`, or add `-all -u` for every declaration.

## Teaching pipelines

`internal/tutor` has one method for each request and passes it to the package of the pipeline. The packages below are in `internal/tutor`.

| Package         | Responsibility                                               |
| --------------- | ------------------------------------------------------------ |
| `chat`          | Answers in the four chat modes                               |
| `discussion`    | Tutor suggestions and autonomous replies                     |
| `struggle`      | Decision whether a student who is stuck gets help            |
| `authoring`     | Competencies, rewriting and inconsistency checks             |
| `agent`         | Loop between a model and its tools                           |
| `artemistools`  | Tools for the data in a request                              |
| `materialtools` | Tools for course content and the position in a lecture       |
| `conversation`  | Stored messages as messages for a model                      |
| `quiz`          | Multiple-choice questions                                    |
| `confidence`    | How certain an answer is                                     |
| `replylanguage` | Language of titles, suggestions, citation labels and quizzes |
| `prompts`       | Templates and tool descriptions                              |
| `modeltext`     | JSON and Markdown in the text of models                      |
| `tutortest`     | Replacements for models, course content and Artemis in tests |

## Search

`internal/search` contains the retrieval for the chat (files `lecture_*.go`, `faq_retrieval.go` and `quiz_material.go`) and the global search (files `global_*.go`). The packages below are in `internal/search`.

| Package    | Responsibility                                                 |
| ---------- | -------------------------------------------------------------- |
| `material` | Passages and FAQs, and whether a student may see them          |
| `citation` | Source IDs and citations in chat answers                       |
| `answer`   | Reading the model output of a global search                    |
| `entity`   | Exercises, exams and other course information from Artemis     |
| `intent`   | Local classifier that decides whether a search needs an answer |

## Ingestion

`internal/ingest` connects the steps, stores their results and checks the stored unit. The packages below are in `internal/ingest`. The first four are the steps in their order.

| Package       | Responsibility                                               |
| ------------- | ------------------------------------------------------------ |
| `video`       | Transcript of a lecture video                                |
| `slides`      | Text and printed numbers of the slides in a PDF              |
| `transcript`  | Transcript as searchable chunks                              |
| `summary`     | Summaries of the slides and of the lecture unit              |
| `census`      | Counts of the stored content for Artemis                     |
| `courseindex` | Access to the rows of one lecture unit or FAQ                |
| `job`         | Progress, model calls, external programs and errors of a job |
| `ingesttest`  | Replacements for models and Artemis in tests, and small PDFs |

## Dependencies

Imports go in one direction. A package never imports one that stands further up in this list:

1. `cmd`
2. `internal/server`, then `internal/worker`
3. `internal/tutor`, `internal/ingest` and `internal/search`, which do not import each other
4. the packages inside these three
5. `internal/callback`, `internal/llm`, `internal/vector`, `internal/language` and `internal/watchdog`
6. `internal/config`, `internal/telemetry`, `internal/api`, `internal/guard` and `internal/pythontext`

The packages in `internal/tutor` use the data types in `internal/search/material` and `internal/search/citation`, but not the search itself. `tutor/agent` declares the interfaces for models and course content that a pipeline needs, and `cmd/pyris` passes in the implementations.

The [pipeline system](./pipeline-system.md) describes the path of a request. See [testing](./testing.md) for the Docker tests and [local setup](./local-setup.md) for the development configuration.
