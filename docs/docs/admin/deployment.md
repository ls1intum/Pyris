---
title: Deployment
---

# Deployment

This guide covers deploying Iris using Docker in both development and production environments.

## Prerequisites

- **Docker** and **Docker Compose** installed on the host machine
- Configuration files prepared (see [LLM Configuration](./llm-configuration.md) and [Artemis Integration](./artemis-integration.md))
- Network access to your LLM provider (OpenAI, Azure, or a local Ollama instance)

## Docker Image

The production profiles under `compose/` pull from `ghcr.io/ls1intum/pyris` by default. Set `PYRIS_DOCKER_TAG` to an exact published tag. Release tags use `pyris-v<VERSION>`, main builds use `pyris-main-<FULL_SHA>` and test builds use `pyris-pr<NUMBER>-<FULL_SHA>`. Check the [compatibility matrix](https://github.com/ls1intum/Pyris#artemis-compatibility) before selecting a release.

:::warning Existing deployments
Before updating these profiles, check your current image. If it comes from EduTelligence, set `PYRIS_IMAGE_REPOSITORY=ghcr.io/ls1intum/edutelligence/iris` in `docker.env` and pin the corresponding release tag. Do not reuse `latest` across repositories. Keep the old image and its configuration together until you have tested the replacement.
:::

## Go service upgrades

Use the image entry point with the same two configuration mounts. Remove any override that starts Uvicorn. Before switching traffic, check the new image against the mounted files with `docker compose -f compose/pyris-dev.yml run --rm --no-deps pyris-app -check-config` for the development profile. For production, select the matching production profile and supply its environment file. This check validates assignments without running a job or contacting model providers.

Configuration files of the Python service stay valid. Read the warnings of the check: Pyris names repeated settings, repeated model IDs and incomplete model entries that no role uses. An incomplete model that a role uses, and a reranker with `request_timeout: 0`, stop the start.

If you maintain your own Compose file, set `stop_grace_period: 45s` for the service. After a stop signal, Pyris claims no new lectures and gives running requests, such as chats, 30 seconds to finish. Then it cancels the lecture jobs that are still running. Artemis starts them again, and Pyris reuses the pages and the transcript that are already stored.

Keep the installation URL, embedding model and vector dimensions unchanged when reusing an existing index. The ingestion version stays at 1, so the upgrade does not make Artemis process existing lectures again. Back up the index before a rollout and verify an owned lecture and FAQ after switching. Keep the previous image and configuration together for rollback.

For local AI, upgrade Pyris first and then Artemis. Older Artemis versions omit the model selection on synchronous lecture searches. Older Pyris versions ignore it. Keep local AI unavailable to users until both sides support the selection and you have checked the model assignments.

The example disables `local_llm_enabled` because it uses a shared cloud embedding model. Before enabling local processing, check that every local or shared model, including embeddings and rerankers, runs inside your institution's network. One model ID without a `local`/`cloud` pair applies to both modes. Pyris cannot verify where that model runs.

Pyris rejects an explicit `LOCAL_AI` request with HTTP 400 when local AI is disabled. A local search falls back to keyword matching when the configured local embedding model differs from a model used to build the shared index. This can miss relevant passages with different wording. Check the warnings from `-check-config` and see [embedding models](./llm-configuration.md#embedding-model-configuration).

Pyris rejects malformed installation URLs and omits prompts, model output and error bodies from telemetry. See [monitoring](./monitoring.md) for the diagnostic information it exports.

## Docker Compose Files

Use the Compose files under `compose/` for new installations. Existing Pyris installations that already use `docker/` keep that path.

| File                                     | Purpose                                                   |
| ---------------------------------------- | --------------------------------------------------------- |
| `pyris.yml`                              | Base service definition (extended by all others)          |
| `pyris-dev.yml`                          | Development: builds locally, mounts `*.local.yml` configs |
| `pyris-production.yml`                   | Production with Nginx (SSL termination)                   |
| `pyris-production-internal.yml`          | Production without Nginx (for reverse-proxy setups)       |
| `pyris-production-external-weaviate.yml` | Production with Nginx and an external Weaviate            |
| `weaviate.yml`                           | Weaviate vector database service                          |
| `nginx.yml`                              | Nginx reverse proxy with SSL                              |

## Configuration Files

Before starting any deployment, create two YAML configuration files:

1. **`application.yml`** -- application settings (API keys, Weaviate connection, LangFuse)
2. **`llm_config.yml`** -- LLM model definitions

For local development, copy the example files:

```bash
cp application.example.yml application.local.yml
cp llm_config.example.yml llm_config.local.yml
```

Edit both files with your actual values. See [LLM Configuration](./llm-configuration.md) for model setup details.

## Development Deployment

Set `weaviate.host` to `weaviate` in `application.local.yml`. Start the stack from the repository root and keep the Weaviate ports on loopback.

```bash
WEAVIATE_BIND_ADDRESS=127.0.0.1 docker compose -f compose/pyris-dev.yml up --build
```

This mounts `application.local.yml` and `llm_config.local.yml` from the repository root and exposes:

- **Iris API**: `http://localhost:8000`
- **API Docs (Swagger)**: `http://localhost:8000/docs` (served when `api_docs_enabled: true` is set in `application.local.yml`)
- **Weaviate REST**: `http://localhost:8001`
- **Weaviate gRPC**: `localhost:50051`

## Production Deployment

### Getting Started

Before launching any production compose file, clone the repository and create your configuration files:

```bash
git clone https://github.com/ls1intum/Pyris.git
cd Pyris
cp application.example.yml application.yml
cp llm_config.example.yml llm_config.yml
```

Edit `application.yml` with your API keys (one per Artemis installation, each with its `allowed_base_urls`) and Weaviate connection details. For the bundled database, set `weaviate.host` to `weaviate`. Run a separate Iris for every environment that holds real data and keep it in a private network, see [Network Layout](./network-layout.md). Edit `llm_config.yml` with your LLM model definitions. See [LLM Configuration](./llm-configuration.md) for model setup details and [Weaviate Setup](./weaviate-setup.md) for database options.

Create a protected `docker.env` file. Use absolute host paths. This example keeps EduTelligence 3.9 for Artemis 10.9.x. For a standalone build, remove the repository override and set the matching Pyris tag.

```dotenv
PYRIS_IMAGE_REPOSITORY=ghcr.io/ls1intum/edutelligence/iris
PYRIS_DOCKER_TAG=3.9
PYRIS_APPLICATION_YML_FILE=/opt/Pyris/application.yml
PYRIS_LLM_CONFIG_YML_FILE=/opt/Pyris/llm_config.yml
```

```bash
chmod 600 application.yml llm_config.yml docker.env
```

Use the tag for your Artemis version and the actual paths on your host. The commands below load this file with `--env-file docker.env`. Add the variables for your chosen profile.

### Option 1: With Nginx (SSL Termination)

Use this when Artemis connects to Pyris over TLS. Restrict access to Pyris to the Artemis servers. Set `WEAVIATE_BIND_ADDRESS=127.0.0.1` in `docker.env` when only the stack and local host processes need the database. The bundled database allows anonymous access. The new profiles publish its ports on loopback by default. See [Network Layout](./network-layout.md).

1. Place the certificate and key for your domain at known paths on the host. The certificate and key included in the repository are for local testing.

2. Add the Nginx variables to `docker.env`.

```dotenv
NGINX_PROXY_SSL_CERTIFICATE_PATH=/path/to/fullchain.pem
NGINX_PROXY_SSL_CERTIFICATE_KEY_PATH=/path/to/priv_key.pem
```

3. Start the stack.

```bash
docker compose --env-file docker.env -f compose/pyris-production.yml up -d
```

Nginx listens on ports **80** and **443** and proxies to the Iris application container.

### Option 2: Without Nginx (Behind Existing Reverse Proxy)

Use this when Iris sits behind an existing reverse proxy (e.g., Traefik, Caddy, or a load balancer).

Use these settings in `docker.env` for a reverse proxy on the same host.

```dotenv
PYRIS_PORT=8000
PYRIS_BIND_ADDRESS=127.0.0.1
WEAVIATE_BIND_ADDRESS=127.0.0.1
```

```bash
docker compose --env-file docker.env -f compose/pyris-production-internal.yml up -d
```

This profile publishes Iris directly on `PYRIS_PORT`. Keep the loopback settings above for a proxy on the same host. For a proxy on another host, set `PYRIS_BIND_ADDRESS` to the private address it can reach.

### Option 3: External Weaviate (No Bundled Weaviate)

Use this when you connect to an externally-managed Weaviate instance (e.g., a separate VM or a shared Weaviate that also serves Artemis global search). This profile starts Pyris and Nginx with your external database endpoint.

Configure your `application.yml` with the external Weaviate connection details (host, ports, TLS flags, API key). Add the Nginx certificate paths shown in Option 1 to `docker.env`, then start the stack:

```bash
docker compose --env-file docker.env -f compose/pyris-production-external-weaviate.yml up -d
```

See [Weaviate Setup](./weaviate-setup.md) for all three Weaviate deployment modes.

## Verifying the Deployment

After starting a production profile, store the Iris API token in a protected curl configuration so it is not exposed in shell history or process arguments:

```bash
read -rsp "Iris API token: " PYRIS_API_TOKEN && printf '\n'
install -m 600 /dev/null .curl-pyris.conf
printf 'header = "Authorization: %s"\n' "$PYRIS_API_TOKEN" > .curl-pyris.conf
unset PYRIS_API_TOKEN

# Health check — Nginx profile (HTTPS)
curl --config .curl-pyris.conf https://pyris.your-domain.com/api/v1/health/

# Health check — internal profile (direct port)
curl --config .curl-pyris.conf http://localhost:${PYRIS_PORT:-8000}/api/v1/health/
```

For a bundled Weaviate profile, probe the locally published REST port:

```bash
curl http://localhost:${WEAVIATE_PORT:-8001}/v1/.well-known/ready
```

For an external or shared Weaviate profile, probe the host, REST port, and TLS scheme configured in `application.yml`. If the server requires an API key, set `header = "Authorization: Bearer <your-weaviate-api-key>"` in a protected curl config and pass that file with `--config`:

```bash
WEAVIATE_SCHEME=https
WEAVIATE_HOST=weaviate.example.com
WEAVIATE_REST_PORT=443
curl --config .curl-weaviate.conf "${WEAVIATE_SCHEME}://${WEAVIATE_HOST}:${WEAVIATE_REST_PORT}/v1/.well-known/ready"
```

For a private server with anonymous access, run the Weaviate curl command with the URL only.

The applicable endpoints should return HTTP 200. The Iris health response should show `"isHealthy": true` with both `Weaviate Vector Database` and `Pipelines` modules reporting `UP`. Remove the protected curl config files after use.

**Managing a running stack:**

```bash
# View logs
docker compose --env-file docker.env -f compose/pyris-production.yml logs -f pyris-app

# Pull the image specified in docker.env and restart
docker compose --env-file docker.env -f compose/pyris-production.yml up -d

# Stop all services
docker compose --env-file docker.env -f compose/pyris-production.yml down
```

## Environment Variables

| Variable                               | Default                        | Description                                                      |
| -------------------------------------- | ------------------------------ | ---------------------------------------------------------------- |
| `PYRIS_IMAGE_REPOSITORY`               | `ghcr.io/ls1intum/pyris`       | Override for an existing EduTelligence deployment                |
| `PYRIS_DOCKER_TAG`                     | --                             | **Required.** Published tag from the selected repository         |
| `PYRIS_APPLICATION_YML_FILE`           | --                             | **Required.** Absolute path to `application.yml` on the host     |
| `PYRIS_LLM_CONFIG_YML_FILE`            | --                             | **Required.** Absolute path to `llm_config.yml` on the host      |
| `PYRIS_PORT`                           | `8000`                         | Host port for Iris (production-internal compose only)            |
| `PYRIS_BIND_ADDRESS`                   | unset (every address)          | Host address the Iris port is published on (production-internal) |
| `WEAVIATE_PORT`                        | `8001`                         | Host port for Weaviate REST API (bundled Weaviate only)          |
| `WEAVIATE_GRPC_PORT`                   | `50051`                        | Host port for Weaviate gRPC (bundled Weaviate only)              |
| `WEAVIATE_BIND_ADDRESS`                | `127.0.0.1`                    | Host address the Weaviate ports are published on (bundled)       |
| `WEAVIATE_VOLUME_MOUNT`                | `./.docker-data/weaviate-data` | Host directory mounted at `/var/lib/weaviate` (bundled)          |
| `PYRIS_TRANSCRIPTION_DATA_DIR`         | `./transcription-data`         | Host directory mounted at `/data/transcription` (Nginx profiles) |
| `NGINX_PROXY_SSL_CERTIFICATE_PATH`     | --                             | **Required (Nginx).** Path to SSL certificate (`fullchain.pem`)  |
| `NGINX_PROXY_SSL_CERTIFICATE_KEY_PATH` | --                             | **Required (Nginx).** Path to SSL private key (`priv_key.pem`)   |
| `APPLICATION_YML_PATH`                 | `/config/application.yml`      | Container-internal config path (set automatically by compose)    |
| `LLM_CONFIG_PATH`                      | `/config/llm_config.yml`       | Container-internal config path (set automatically by compose)    |

The following environment variables are used for monitoring (see [Monitoring](./monitoring.md)). Set them in the `env_vars` section of `application.yml`, not in `docker.env`:

| Variable                   | Default       | Description                        |
| -------------------------- | ------------- | ---------------------------------- |
| `SENTRY_DSN`               | _unset_       | Sentry DSN; unset turns Sentry off |
| `SENTRY_ENVIRONMENT`       | `development` | Sentry environment tag             |
| `SENTRY_ENABLE_TRACING`    | `False`       | Enable Sentry performance tracing  |
| `SENTRY_SERVER_NAME`       | `localhost`   | Server name reported to Sentry     |
| `SENTRY_RELEASE`           | `None`        | Release tag for Sentry             |
| `SENTRY_ATTACH_STACKTRACE` | `False`       | Attach stack traces to all events  |

## Health Endpoint

Iris exposes a health check at:

```
GET /api/v1/health/
```

:::warning
The health endpoint requires authentication. Pass the API token in the `Authorization` header.
:::

The response includes the overall health status and per-module details (Weaviate connectivity, pipeline availability):

```json
{
  "isHealthy": true,
  "modules": {
    "Weaviate Vector Database": { "status": "UP" },
    "Pipelines": { "status": "UP" }
  }
}
```

Use this endpoint for Docker health checks or load balancer probes.

## Resource Considerations

- **Iris application**: Size CPU and memory for the configured ingestion concurrency and your largest decks and videos. Measure the container under load before changing `PYRIS_MEMORY_LIMIT`.
- **Weaviate**: Resource usage depends on the volume of indexed lecture content. Weaviate persists data to a volume mount at `/var/lib/weaviate`. Allocate at least 4 GB RAM for production workloads.
- **Weaviate disk warnings**: Weaviate is configured to warn at 80% disk usage (`DISK_USE_WARNING_PERCENTAGE=80`).

:::tip
Monitor Weaviate's disk usage in production. Above 90% (Weaviate's default `DISK_USE_READONLY_PERCENTAGE`), Weaviate sets every shard read-only. Ingestion runs then fail at their write and show as failed in Artemis, while retrieval keeps working on what is stored. From Weaviate 1.36 on, which the Iris compose files use, shards go back to `READY` by themselves once disk usage drops below the limit. Older versions keep them read-only until you set each shard back with `PUT /v1/schema/<collection>/shards/<shard>` and `{"status": "READY"}`.
:::

## Managing Containers

**Stop all services:**

```bash
docker compose --env-file docker.env -f <compose-file> down
```

**View logs:**

```bash
docker compose --env-file docker.env -f <compose-file> logs -f pyris-app
```

**Apply configuration changes with the published image**

Pyris reads the model configuration at startup. After editing a mounted configuration file, recreate only the application. For profiles with Nginx, reload it once Pyris is healthy so it resolves the new container address.

```bash
unset PYRIS_DOCKER_TAG PYRIS_IMAGE_REPOSITORY
docker compose --env-file docker.env -f <compose-file> up -d --no-build --no-deps --force-recreate pyris-app
# Only with Nginx, after Pyris has started:
docker compose --env-file docker.env -f <compose-file> exec -T nginx nginx -s reload
```

## Updating Iris

To update a production deployment:

1. Update `PYRIS_DOCKER_TAG` in `docker.env`. When switching to a standalone image, remove the EduTelligence repository override. Clear any previously exported values in the same shell so Compose reads the file. Verify the resolved repository and tag before restarting.

```bash
unset PYRIS_DOCKER_TAG PYRIS_IMAGE_REPOSITORY
docker compose --env-file docker.env -f compose/pyris-production.yml config --images
```

2. Recreate the containers:

```bash
docker compose --env-file docker.env -f compose/pyris-production.yml up -d
```

Use the same project name, file, and environment file as your current deployment. The production profiles pull the image for the selected tag when you run `up`.

## Legacy Pyris installations

The original `docker/` production profiles still use the old Pyris application layout and Weaviate 1.25.3. Keep your existing Git revision, image digest and data directories together. Do not select a new `pyris-*` image tag with these profiles.

:::danger
Never mount a Weaviate 1.25.3 data directory directly into the 1.37.9 service in `compose/`. Back up the database, restore it into an isolated copy and test the [Weaviate upgrade](https://docs.weaviate.io/deploy/migration) one minor version at a time. Verify the data before switching. To roll back, restore the original snapshot with its matching version.
:::

If the database runs on a separate server, leave it in place and use the external profile. For a bundled database, check the actual installed version and use only a compatible, upgraded copy. Follow the project and mount checks below.

## Migration from EduTelligence

When moving an EduTelligence installation from `iris/docker/` to `compose/`, record the old Git ref, Compose invocation, project name, mounted host paths, database endpoint, and resolved image digest before switching.

1. Choose the matching profile. Keep the external Weaviate profile if you already use a separate or shared database.
2. Use absolute paths in `docker.env` for the two configuration files, Nginx certificates and, where applicable, the existing `WEAVIATE_VOLUME_MOUNT` and `PYRIS_TRANSCRIPTION_DATA_DIR`. The relative defaults resolve under the Compose file's directory. Keep the same database endpoint.
3. Pass the original project name with `--project-name`. Run `docker compose` with that flag, the environment file, and the new profile followed by `config`. Compare the services, resolved mounts, and images with the old configuration before starting anything.
4. Back up the data directories. Stop the old stack before starting the new one against the same data. Run the health checks and confirm that you can retrieve existing content.

For rollback, stop the new stack without deleting volumes. Restore the original checkout, Compose command, environment and mount paths. Verify that the original image resolves to the recorded digest before restarting it. Repeat the health checks with the restored stack.

The [historical EduTelligence deployment guide](https://github.com/ls1intum/edutelligence/blob/7fe1df7c3/iris/docs/docs/admin/deployment.md) has the original paths and commands.
