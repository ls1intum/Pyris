---
title: Local setup
---

# Local setup

Use Docker Compose for a complete Pyris installation. It includes the native intent classifier, its tokenizer, the media tools and a separate Weaviate container. For a test with synthetic data and no model credentials, use the [compatibility tests](./testing.md#compatibility-tests).

## Configuration

From the repository root, copy the examples once. Keep any existing local configuration.

```bash
cp application.example.yml application.local.yml
cp llm_config.example.yml llm_config.local.yml
```

Set an installation key in `api_keys`. Use the same key as `artemis.iris.secret-token` in Artemis. Restrict its `allowed_base_urls` to the `server.url` that Artemis announces. The URL must be reachable **from Pyris** for callbacks and ingestion jobs. A container can reach a host application via `host.docker.internal` on Docker Desktop.

In `llm_config.local.yml`, keep the providers you use and supply their credentials. In `application.local.yml`, match every configured role to an entry's `id`. See [model configuration](../admin/llm-configuration.md) for provider settings. Set `api_docs_enabled: true` to inspect the contract at `/openapi.json` or try requests at `/docs`.

## Docker Compose

Set `weaviate.host` to `weaviate` and run the development profile from the repository root.

```bash
docker compose -f compose/pyris-dev.yml up --build
```

In a second terminal, check the service with your configured key.

```bash
curl -fsS -H "Authorization: $PYRIS_KEY" http://localhost:8000/api/v1/health/
```

Check both `isHealthy` and the status of the Weaviate module. Chat can still work when retrieval is degraded. For the first global search, look for `Intent classifier ready` in the Pyris log. Model initialization runs concurrently with HTTP startup.

Stop the stack with `docker compose -f compose/pyris-dev.yml down`. The development profile keeps database files in `compose/.docker-data`. Never point the test stack at a database containing course data.

## Running Go on the host

Install the Go version in `go.mod` and set `weaviate.host` to `127.0.0.1`. Run the database in Docker and start the service in the repository root.

```bash
docker compose -f compose/weaviate.yml up -d
export APPLICATION_YML_PATH="$PWD/application.local.yml"
export LLM_CONFIG_PATH="$PWD/llm_config.local.yml"
go run ./cmd/pyris -host 127.0.0.1 -port 8000
```

The default Go build works without native inference libraries. It logs a warning and allows answer generation for every search query. For production behavior, use the Docker build. It compiles with `CGO_ENABLED=1` and `-tags=intent_onnx`, links the Rust tokenizer, and sets `INTENT_MODEL_DIR` and `INTENT_ONNX_LIBRARY` to the verified files in the image.

Local PDF processing uses `mutool`. Video ingestion needs `ffmpeg` and `ffprobe`, plus `yt-dlp` and Deno for YouTube. These executables are already present in the image.

## Port conflicts

The default ports are 8000 for Pyris, 8001 for Weaviate HTTP and 50051 for gRPC. For a host build, change the HTTP port with `-port`. If you override `WEAVIATE_PORT` or `WEAVIATE_GRPC_PORT`, match the corresponding host port in your local settings.
