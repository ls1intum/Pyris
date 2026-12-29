# Pyris

Pyris is an intermediary system that connects the [Artemis](https://github.com/ls1intum/Artemis) platform with various
Large Language Models (LLMs). It provides a REST API that allows Artemis to interact with different pipelines based on
specific tasks.

Currently, Pyris powers [Iris](https://artemis.cit.tum.de/about-iris), a virtual AI tutor that assists students with
their programming exercises on Artemis in a pedagogically meaningful way.

[Documentation](https://ls1intum.github.io/Pyris/) · [Installation](docs/docs/admin/deployment.md) · [Issues](https://github.com/ls1intum/Pyris/issues)

## Development

The service is written in Go. The Docker image includes the native search classifier and the media tools. See [local setup](docs/docs/developer/local-setup.md), [testing](docs/docs/developer/testing.md) and the [project structure](docs/docs/developer/project-structure.md).

## Artemis compatibility

Choose the Pyris release for your Artemis version. The rows below come from the
[historical EduTelligence matrix](https://github.com/ls1intum/edutelligence/blob/7fe1df7c3/iris/docs/docs/overview/compatibility.md) and refer only to Pyris.
The Pyris team adds a row for each standalone release after testing it with Artemis.

| Artemis version | Pyris version | Release                                                                               |
| --------------- | ------------- | ------------------------------------------------------------------------------------- |
| 10.9.x          | 3.9.x         | [EduTelligence v3.9](https://github.com/ls1intum/edutelligence/releases/tag/v3.9)     |
| 10.8.x          | 3.8.x         | [EduTelligence v3.8](https://github.com/ls1intum/edutelligence/releases/tag/v3.8)     |
| 10.7.x          | 3.7.x         | [EduTelligence v3.7](https://github.com/ls1intum/edutelligence/releases/tag/v3.7)     |
| 10.6.x          | 3.6.x         | [EduTelligence v3.6](https://github.com/ls1intum/edutelligence/releases/tag/v3.6)     |
| 10.5.x          | 3.5.x         | [EduTelligence v3.5](https://github.com/ls1intum/edutelligence/releases/tag/v3.5)     |
| 10.4.x          | 3.4.x         | [EduTelligence v3.4](https://github.com/ls1intum/edutelligence/releases/tag/v3.4)     |
| 10.3.x          | 3.3.x         | [EduTelligence v3.3](https://github.com/ls1intum/edutelligence/releases/tag/v3.3)     |
| 10.2.x          | 3.2.x         | [EduTelligence v3.2](https://github.com/ls1intum/edutelligence/releases/tag/v3.2)     |
| 10.1.x          | 3.1.x         | [EduTelligence v3.1](https://github.com/ls1intum/edutelligence/releases/tag/v3.1)     |
| 10.0.x          | 3.0.x         | [EduTelligence v3.0](https://github.com/ls1intum/edutelligence/releases/tag/v3.0)     |
| 9.7.x - 9.9.x   | 2.7.x         | [EduTelligence v2.7](https://github.com/ls1intum/edutelligence/releases/tag/v2.7)     |
| 9.6.x           | 2.6.x         | [EduTelligence v2.6](https://github.com/ls1intum/edutelligence/releases/tag/v2.6)     |
| 9.5.x           | 2.5.x         | [EduTelligence v2.5](https://github.com/ls1intum/edutelligence/releases/tag/v2.5)     |
| 9.4.x           | 2.4.x         | [EduTelligence v2.4](https://github.com/ls1intum/edutelligence/releases/tag/v2.4)     |
| 9.3.x           | 2.3.x         | [EduTelligence v2.3](https://github.com/ls1intum/edutelligence/releases/tag/v2.3)     |
| 9.2.x           | 2.2.x         | [EduTelligence v2.2](https://github.com/ls1intum/edutelligence/releases/tag/v2.2)     |
| 9.1.x           | 2.1.x         | [EduTelligence v2.1.0](https://github.com/ls1intum/edutelligence/releases/tag/v2.1.0) |
| 9.0.x           | 2.0.x         | [EduTelligence v2.0.0](https://github.com/ls1intum/edutelligence/releases/tag/v2.0.0) |
| 8.8.x           | 1.8.0         | [EduTelligence v1.8.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.8.0) |
| 8.7.2 - 8.7.4   | 1.7.2         | [EduTelligence v1.7.2](https://github.com/ls1intum/edutelligence/releases/tag/v1.7.2) |
| 8.7.0 - 8.7.1   | 1.7.0         | [EduTelligence v1.7.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.7.0) |
| 8.6.2 - 8.6.4   | 1.6.2         | [EduTelligence v1.6.2](https://github.com/ls1intum/edutelligence/releases/tag/v1.6.2) |
| 8.6.0 - 8.6.1   | 1.6.0         | [EduTelligence v1.6.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.6.0) |
| 8.5.x           | 1.5.x         | [EduTelligence v1.5.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.5.0) |
| 8.4.0 - 8.4.4   | 1.4.x         | [EduTelligence v1.4.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.4.0) |
| 8.3.0 - 8.3.4   | 1.3.x         | [EduTelligence v1.3.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.3.0) |
| 8.1.0 - 8.2.4   | 1.1.x         | [EduTelligence v1.1.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.1.0) |
| 8.0.x           | 1.0.x         | [EduTelligence v1.0.0](https://github.com/ls1intum/edutelligence/releases/tag/v1.0.0) |

Follow the [deployment guide](docs/docs/admin/deployment.md) for a new installation.
For paths and commands used before the repository split, see the [EduTelligence deployment guide](https://github.com/ls1intum/edutelligence/blob/7fe1df7c3/iris/docs/docs/admin/deployment.md).

## Features

- **Exercise Support**: Empowers Iris to provide feedback on programming exercises, enhancing the learning experience
  for students. Iris analyzes submitted code, feedback, and build logs generated by Artemis to provide detailed
  insights.

- **Course Content Support**: Leverages RAG (Retrieval-Augmented Generation) to enable Iris to provide detailed
  explanations for course content, making it easier for students to understand complex topics based on
  instructor-provided learning materials.

- **Competency Generation**: Automates the generation of competencies for courses, reducing manual effort in creating
  Artemis competencies.

- **MCQ Generation**: The course and lecture chat pipelines can generate interactive multiple-choice questions when
  prompted by students. The LLM responds with a structured JSON object (`"type": "mcq"`) that Artemis renders as an
  interactive quiz widget in the chat.

## Global Search instance ownership

The synchronous `POST /api/v1/search/lectures` request requires `artemisBaseUrl`.
The asynchronous Global Search request uses its existing `settings.artemisBaseUrl`.
Artemis supplies its configured `server.url`; this is a trusted server identity,
not a value from the student's search input. Blank or missing identity is rejected.
Deploy callers that send this field before enabling the secured Iris endpoint.

Give each installation a separate key and set its `allowed_base_urls` in the application configuration. A key with no list may act for any installation. The authorization check accepts equivalent host names, default ports and trailing slashes. The vector index uses the exact stored URL, so keep the original `server.url` when upgrading.

## Setup

### Local development

Copy `application.example.yml` and `llm_config.example.yml` to `application.local.yml` and `llm_config.local.yml`. Set an installation key and configure the provider IDs and credentials. See [model configuration](docs/docs/admin/llm-configuration.md). Check the assignments without contacting a model or database.

```bash
export APPLICATION_YML_PATH="$PWD/application.local.yml"
export LLM_CONFIG_PATH="$PWD/llm_config.local.yml"
go run ./cmd/pyris -check-config
```

For the host build, use the Go version in `go.mod` and a local Weaviate instance. Run `go run ./cmd/pyris -host 127.0.0.1`. The host build without `-tags=intent_onnx` uses the fallback that allows global search answers for every query. For the native classifier and media processing, use the Docker profile below.

### API changes

Edit [the OpenAPI contract](api/openapi.json) and run `go generate ./internal/api`. Commit the document and generated bindings together. Artemis uses the same document to generate its Spring HTTP interface. See [domain models](docs/docs/developer/domain-models.md) for the update procedure.

### Tests

```bash
go test -race -cover ./...
go vet ./...
pre-commit run --all-files
```

The following tests use synthetic data, the pinned Python reference and disposable Weaviate databases. They need no provider credentials.

```bash
export COMPOSE_FILE=integration/compose.yml
export COMPOSE_PROJECT_NAME=pyris-compat
docker compose run --build --rm --use-aliases parity
docker compose run --build --rm checks
docker compose --profile checks down -v
unset COMPOSE_FILE COMPOSE_PROJECT_NAME
```

### Docker Setup

Deploying Pyris using Docker ensures a consistent environment and simplifies the deployment process.

#### Prerequisites

- **Docker**: Install Docker from the [official website](https://www.docker.com/get-started).
- **Docker Compose**: Comes bundled with Docker Desktop or install separately on Linux.
- **Clone the Pyris Repository**: If not already done, clone the repository.
- **Create Configuration Files**: Create the `application.local.yml` and `llm_config.local.yml` files as described in
  the [Local Development Setup](#local-development-setup) section.

  ```bash
  git clone https://github.com/ls1intum/Pyris.git Pyris
  cd Pyris
  ```

#### Docker Compose Files

- **Development**: `compose/pyris-dev.yml`
- **Production with Nginx**: `compose/pyris-production.yml`
- **Production without Nginx**: `compose/pyris-production-internal.yml`
- **Production with external Weaviate**: `compose/pyris-production-external-weaviate.yml`

Keep existing Pyris installations on their current `docker/` production profile. The legacy database
uses Weaviate 1.25.3. [Prepare a staged database upgrade](docs/docs/admin/deployment.md#legacy-pyris-installations)
before moving any existing data to the new profiles. For local builds use `compose/pyris-dev.yml`. See
the [deployment guide](docs/docs/admin/deployment.md#migration-from-edutelligence)
for moving an EduTelligence deployment to `compose/`.

#### Running the Containers

##### **Development Environment**

Set `weaviate.host` to `weaviate` in `application.local.yml` so Pyris reaches
the bundled database inside Docker.

1. **Start the Containers**

   ```bash
   WEAVIATE_BIND_ADDRESS=127.0.0.1 docker compose -f compose/pyris-dev.yml up --build
   ```

   - Builds the Pyris application.
   - Starts Pyris and Weaviate in development mode.
   - Mounts local configuration files for easy modification.

2. **Access the Application**
   - Application URL: [http://localhost:8000](http://localhost:8000)
   - API Docs: [http://localhost:8000/docs](http://localhost:8000/docs) (needs `api_docs_enabled: true`)

##### **Production Environment**

Set `PYRIS_DOCKER_TAG` in `docker.env` to a published tag from `ghcr.io/ls1intum/pyris`.
To keep an EduTelligence image, set `PYRIS_IMAGE_REPOSITORY=ghcr.io/ls1intum/edutelligence/iris`
and pin its tag before updating the profiles. Include absolute paths to both
configuration files and the bind addresses for your network. See the
[production setup](docs/docs/admin/deployment.md#production-deployment). Make
sure the application configuration uses `weaviate` as its database host when
running the bundled database.

###### **Option 1: With Nginx**

1. **Prepare SSL Certificates**
   - Place your SSL certificate (`fullchain.pem`) and private key (`priv_key.pem`) in the specified paths or update the
     paths in the Docker Compose file.

2. **Start the Containers**

   ```bash
   docker compose --env-file docker.env -f compose/pyris-production.yml up -d
   ```

   - Pulls the Pyris image with the tag you set in `docker.env`.
   - Starts Pyris, Weaviate, and Nginx.
   - Nginx handles SSL termination and reverse proxying.

3. **Access the Application**
   - Application URL: `https://your-domain.com`

###### **Option 2: Without Nginx**

1. **Start the Containers**

   ```bash
   docker compose --env-file docker.env -f compose/pyris-production-internal.yml up -d
   ```

   - Pulls the Pyris image with the tag you set in `docker.env`.
   - Starts Pyris and Weaviate.

2. **Access the Application**
   - Application URL: [http://localhost:8000](http://localhost:8000)

###### External Weaviate

Configure the database endpoint and credentials in `application.yml`. This
profile starts Pyris and Nginx. Use the same certificate settings as Option 1.

```bash
docker compose --env-file docker.env -f compose/pyris-production-external-weaviate.yml up -d
```

See [external Weaviate setup](docs/docs/admin/weaviate-setup.md#mode-2-external-weaviate).

---

#### Managing the Containers

- **Stop the Containers**

  ```bash
  docker compose -f <compose-file> down
  ```

  Replace `<compose-file>` with the appropriate Docker Compose file.

- **View Logs**

  ```bash
  docker compose -f <compose-file> logs -f <service-name>
  ```

  Example:

  ```bash
  docker compose -f compose/pyris-dev.yml logs -f pyris-app
  ```

- **Rebuild Containers**

  If you've made changes to the code or configurations:

  ```bash
  docker compose -f <compose-file> up --build
  ```

#### Customizing Configuration

- **Environment Variables**

  You can customize settings using environment variables:
  - `PYRIS_DOCKER_TAG`: Specifies the Pyris Docker image tag.
  - `PYRIS_APPLICATION_YML_FILE`: Path to your `application.yml` file.
  - `PYRIS_LLM_CONFIG_YML_FILE`: Path to your `llm_config.yml` file.
  - `PYRIS_PORT`: Host port for Pyris application (default is `8000`).
  - `WEAVIATE_PORT`: Host port for Weaviate REST API (default is `8001`).
  - `WEAVIATE_GRPC_PORT`: Host port for Weaviate gRPC interface (default is `50051`).
  - `WEAVIATE_BIND_ADDRESS`: The bundled database binds to `127.0.0.1` by default. Keep it private.
  - `PYRIS_BIND_ADDRESS`: The internal profile publishes Pyris on every address unless you set this to a private or loopback address.

- **Configuration Files**

  Modify configuration files as needed:
  - **Pyris Configuration**: Update `application.yml` and `llm_config.yml`.
    - `application.yml` must include an `llm_configuration` section that maps pipeline `implementation_id`s to variant IDs and roles with `local`/`cloud` LLM IDs (matching `llm_config.yml` `id`). Use `application.example.yml` as a template.
    - After changing a model ID, update every role that points to it and run `go run ./cmd/pyris -check-config` with both configuration paths set.

  - **Weaviate Configuration**: Adjust settings in `compose/weaviate.yml`.
  - **Nginx Configuration**: Modify Nginx settings in `compose/nginx.yml` and related config files.

## Troubleshooting

- **Port Conflicts**

  If you encounter port conflicts, change the host ports using environment variables:

  ```bash
  export PYRIS_PORT=8080
  ```

- **Permission Issues**

  Ensure you have the necessary permissions for files and directories, especially for SSL certificates.

- **Docker Resources**

  If services fail to start, ensure Docker has sufficient resources allocated.
