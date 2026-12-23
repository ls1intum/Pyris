---
title: Configuration
---

# Configuration

Iris is configured through two YAML files and environment variables. This page documents all configuration options and how they are loaded.

## Configuration Files

| File                                        | Purpose                                    | Env Variable           |
| ------------------------------------------- | ------------------------------------------ | ---------------------- |
| `application.yml` / `application.local.yml` | App settings: API keys, Weaviate, LangFuse | `APPLICATION_YML_PATH` |
| `llm_config.yml` / `llm_config.local.yml`   | LLM model definitions                      | `LLM_CONFIG_PATH`      |

Both paths are specified via environment variables. The `.local.yml` variants are for development and are gitignored.

## Application Configuration

`internal/config` reads `APPLICATION_YML_PATH`, applies its `env_vars` entries and loads the models from `LLM_CONFIG_PATH`. Run `go run ./cmd/pyris -check-config` from the repository root to verify the files, model assignments and feature availability. This check makes no network requests.

`decode` in `internal/config/yaml.go` keeps the rules of the former Python loader: the last of two equal keys applies, and `yes`, `no`, `on`, `off` and quoted numbers or booleans have the type of their setting. Its errors contain the line and the setting, never the value.

### Full Example

```yaml title="application.local.yml"
api_keys:
  - token: "your-secret-token"

weaviate:
  host: "localhost"
  port: 8001
  grpc_port: 50051

langfuse:
  enabled: false
  public_key: "pk-lf-..."
  secret_key: "sk-lf-..." # pragma: allowlist secret
  host: "https://cloud.langfuse.com"

env_vars:
  SENTRY_ENVIRONMENT: "development"
```

### Section Reference

#### `api_keys`

List of API tokens that Artemis uses to authenticate with Iris:

```yaml
api_keys:
  - token: "your-secret-token"
    allowed_base_urls:
      - "https://artemis.example.org"
```

For every API request Pyris compares the SHA-256 digest of the supplied key with each configured digest in constant time. Send the key as the entire `Authorization` header.

| Field               | Type   | Default | Description                                                                                                                                                                                                              |
| ------------------- | ------ | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `token`             | string |         | The value that Artemis sends in the `Authorization` header (`iris.secret-token` in Artemis)                                                                                                                              |
| `allowed_base_urls` | list   | `[]`    | Base URLs of the Artemis installations that may use the key. Empty accepts every base URL. A request that names another base URL is answered with `403`. An entry that is not an http(s) base URL stops Iris at start-up |

Requests can carry the installation URL in `artemisBaseUrl`, `baseUrl`, `base_url` or the `X-Artemis-Base-Url` health header. Apply the installation check in `internal/server` before using it. `config.NormalizeBaseURL` normalizes scheme, host, default ports and trailing slashes for authorization. Preserve the exact supplied URL when querying the index. Cover denied access in the HTTP tests when adding an operation.

#### `api_docs_enabled`

Serves the interactive API documentation (`/docs`, `/redoc`) and the schema (`/openapi.json`). Default `false`. Set it to `true` in the local configuration during development.

#### `weaviate`

Connection settings for the Weaviate vector database:

| Field       | Type   | Description                           |
| ----------- | ------ | ------------------------------------- |
| `host`      | string | Weaviate hostname (e.g., `localhost`) |
| `port`      | int    | REST API port (default: `8001`)       |
| `grpc_port` | int    | gRPC port (default: `50051`)          |

#### `langfuse`

Optional [LangFuse](https://langfuse.com/) observability integration:

| Field        | Type   | Default                      | Description                                 |
| ------------ | ------ | ---------------------------- | ------------------------------------------- |
| `enabled`    | bool   | `false`                      | Enable/disable LangFuse tracing             |
| `public_key` | string | `null`                       | LangFuse public key (required when enabled) |
| `secret_key` | string | `null`                       | LangFuse secret key (required when enabled) |
| `host`       | string | `https://cloud.langfuse.com` | LangFuse server URL                         |

:::warning
When `enabled: true`, both `public_key` and `secret_key` must be provided. Pyris rejects incomplete settings at startup.
:::

#### `env_vars`

Arbitrary environment variables set at startup. Useful for Sentry configuration and other runtime settings:

```yaml
env_vars:
  SENTRY_ENVIRONMENT: "staging"
  SENTRY_SERVER_NAME: "iris-staging-01"
```

## LLM Configuration

Each list entry describes one provider model. Its unique `id` is the name used by `llm_configuration` in the application file. Pyris ignores an incomplete entry that no role uses and logs a warning. See [variant selection](./variant-system.md#model-selection) for a role mapping.

### Full Example

```yaml title="llm_config.local.yml"
# Chat models
- id: oai-gpt-5-mini
  name: GPT 5 Mini
  description: GPT 5 Mini on OpenAI
  type: openai_chat
  model: gpt-5-mini
  api_key: "<your-key>"
  cost_per_million_input_token: 0.4
  cost_per_million_output_token: 1.6

# Azure chat model
- id: azure-gpt-5-mini
  name: GPT 5 Mini (Azure)
  description: GPT 5 Mini on Azure
  type: azure_chat
  endpoint: "<your-endpoint>"
  api_version: "2025-04-01-preview"
  azure_deployment: gpt-5-mini
  model: gpt-5-mini
  api_key: "<your-key>"
  cost_per_million_input_token: 0.4
  cost_per_million_output_token: 1.6

# Embedding model
- id: oai-embedding-small
  name: Embedding Small
  description: Embedding Small 8k
  type: openai_embedding
  model: text-embedding-3-small
  api_key: "<your-key>"
  cost_per_million_input_token: 0.02

# Reranker
- id: cohere
  name: Cohere Client V2
  description: Cohere V2 client
  type: cohere_azure
  model: rerank-multilingual-v3.5
  endpoint: "<your-endpoint>"
  api_key: "<your-key>"
  cost_per_1k_requests: 2

# Or use a local no-network fallback when no reranking service is available
- id: passthrough-reranker
  name: Passthrough reranker
  description: Preserve vector-search order
  type: passthrough_reranker
  model: passthrough
  cost_per_1k_requests: 0
```

### Parameter Reference

| Parameter                       | Required     | Description                                                                            |
| ------------------------------- | ------------ | -------------------------------------------------------------------------------------- |
| `id`                            | Yes          | Unique identifier across all models                                                    |
| `type`                          | Yes          | Model type (see below)                                                                 |
| `model`                         | Yes          | Vendor model name (e.g., `gpt-5-mini`)                                                 |
| `api_key`                       | Provider     | API key for external providers; omit for passthrough                                   |
| `endpoint`                      | Azure/Cohere | Provider endpoint URL                                                                  |
| `host`                          | Ollama       | Ollama server host URL                                                                 |
| `base_url`                      | No           | OpenAI-compatible endpoint for `openai_chat` (e.g. Logos, vLLM)                        |
| `extra_body`                    | No           | Provider-specific request fields, e.g. Qwen3 `chat_template_kwargs`                    |
| `leading_system_message_only`   | No           | Rewrite later system messages for templates that reject them (Qwen3.x)                 |
| `reasoning_token_allowance`     | No           | Tokens added to each pipeline's `max_tokens` for reasoning models (default `0`)        |
| `request_timeout_seconds`       | No           | Client timeout per request; one retry after a timeout (default `300`)                  |
| `api_version`                   | Azure        | Azure API version                                                                      |
| `azure_deployment`              | Azure        | Azure deployment name                                                                  |
| `tools`                         | No           | Supported tool types (default: `[]`)                                                   |
| `use_responses_api`             | No           | Use the OpenAI Responses API instead of Chat Completions (`openai_chat`, `azure_chat`) |
| `strict_tools`                  | No           | Send tool schemas with `strict: true`. Unset: on for the Responses API, off otherwise  |
| `supports_tool_choice`          | No           | Whether the endpoint honours `tool_choice` (default `true`)                            |
| `replay_reasoning_items`        | No           | Responses API: send encrypted reasoning items back within a tool loop (default `true`) |
| `replay_reasoning_content`      | No           | Chat Completions: send reasoning text back with its tool-call turn (default `false`)   |
| `supports_structured_output`    | No           | Whether the endpoint enforces a JSON schema; otherwise JSON mode (default `true`)      |
| `cost_per_million_input_token`  | No           | Cost tracking: input token price                                                       |
| `cost_per_million_output_token` | No           | Cost tracking: output token price                                                      |
| `cost_per_1k_requests`          | No           | Cost tracking: per-request price (rerankers)                                           |

### Output budgets and reasoning models

Prompts and schemas set the output length: the session title has 2 to 5 words, the global search answer stays under 300 words, and the lecture, segment and transcription summaries stay under 1,000 words. Pipelines with such a bounded output (session title, global search answer, ingestion summaries, guide refinement) send only an emergency limit, `max_tokens` = 16,000. It stops a runaway generation and is far above any normal output, so a reasoning model does not run out of tokens while it reasons. It stays below 16,384, the smallest output cap of the OpenAI models in `llm_config.example.yml` (gpt-4o-mini); providers reject a larger `max_tokens` for such models. The chat agent itself sends no `max_tokens`.

`reasoning_token_allowance` is added to the emergency limit. With the emergency limit it is normally not needed; keep the sum below the model's output cap (for gpt-4o-mini, an allowance of at most 384).

On vLLM-served models (Logos), the prompt and `max_tokens` together must fit into the model's context window. The largest prompt is context window − 16,000 − `reasoning_token_allowance`. For a 131,072-token context (for example gpt-oss-120b) that is about 115,000 tokens without an allowance, and 110,976 with an allowance of 4,096. The lecture unit summary sends all segment summaries of a unit in one prompt; a unit whose summaries exceed that size fails to ingest.

If a call still reaches the limit: the session title is not updated, the global search shows the sources without an answer and logs a warning, and other pipelines raise an error (handling depends on the caller). This applies to models on the Responses API (`use_responses_api: true`); on Chat Completions a cut call returns empty or truncated text instead. The limit and `reasoning_token_allowance` apply to OpenAI-type entries (`openai_chat`, `azure_chat`); Ollama entries send no token limit.

### Model types

| Role                | Provider types                                        |
| ------------------- | ----------------------------------------------------- |
| Chat                | `openai_chat`, `azure_chat`, `ollama`                 |
| Embeddings          | `openai_embedding`, `azure_embedding`, `ollama`       |
| Audio transcription | `openai_whisper`, `azure_whisper`                     |
| Reranking           | `cohere_azure`, `vllm_rerank`, `passthrough_reranker` |

A custom OpenAI endpoint accepts raw embedding text. The standard OpenAI and Azure embedding paths tokenize and split long inputs before sending them. Keep the embedding model consistent between ingestion and retrieval. For transcription, set `transcription.whisper_model` to the model entry's `id`.

## Environment Variables

Beyond the two config file paths, Iris uses these environment variables:

| Variable                   | Purpose                            | Default       |
| -------------------------- | ---------------------------------- | ------------- |
| `APPLICATION_YML_PATH`     | Path to application config         | _Required_    |
| `LLM_CONFIG_PATH`          | Path to LLM config                 | _Required_    |
| `SENTRY_DSN`               | Sentry DSN; unset turns Sentry off | _unset_       |
| `SENTRY_ENVIRONMENT`       | Sentry environment name            | `development` |
| `SENTRY_SERVER_NAME`       | Sentry server identifier           | `localhost`   |
| `SENTRY_RELEASE`           | Sentry release version             | `None`        |
| `SENTRY_ENABLE_TRACING`    | Enable Sentry performance tracing  | `False`       |
| `SENTRY_ATTACH_STACKTRACE` | Attach stack traces to events      | `False`       |

Additional environment variables can be injected via the `env_vars` section of `application.yml`.

## Docker Configuration

When running with Docker, configuration files are mounted into the container. The Docker Compose environment variables control paths and ports:

| Variable                     | Default                  | Purpose                                                     |
| ---------------------------- | ------------------------ | ----------------------------------------------------------- |
| `PYRIS_IMAGE_REPOSITORY`     | `ghcr.io/ls1intum/pyris` | Image repository for production profiles                    |
| `PYRIS_DOCKER_TAG`           | —                        | Required image tag for production profiles                  |
| `PYRIS_APPLICATION_YML_FILE` | —                        | Path to application config on host                          |
| `PYRIS_LLM_CONFIG_YML_FILE`  | —                        | Path to LLM config on host                                  |
| `PYRIS_PORT`                 | `8000`                   | Host port for the Iris application                          |
| `PYRIS_BIND_ADDRESS`         | unset                    | Host address of the Iris port (production-internal compose) |
| `WEAVIATE_PORT`              | `8001`                   | Host port for Weaviate REST API                             |
| `WEAVIATE_GRPC_PORT`         | `50051`                  | Host port for Weaviate gRPC                                 |
| `WEAVIATE_BIND_ADDRESS`      | unset                    | Host address of the Weaviate ports                          |

See [Local Setup](./local-setup.md) for Docker setup instructions.
