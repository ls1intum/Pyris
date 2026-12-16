---
title: Weaviate Setup
---

# Weaviate Setup

Iris uses [Weaviate](https://weaviate.io/) as its vector database to store and retrieve lecture content, transcriptions, and FAQ embeddings for Retrieval-Augmented Generation (RAG).

## Deployment Modes

Iris supports three Weaviate deployment modes. Choose one based on your infrastructure.

### Mode 1: Bundled Weaviate (Default)

Use the bundled database for a standalone Pyris installation. Weaviate runs in the same Compose stack.

**Compose files that include bundled Weaviate:**

| File                                    | Use case                                       |
| --------------------------------------- | ---------------------------------------------- |
| `compose/weaviate.yml`                  | Base Weaviate service definition               |
| `compose/pyris-production.yml`          | Production with Nginx — includes `weaviate`    |
| `compose/pyris-production-internal.yml` | Production without Nginx — includes `weaviate` |
| `compose/pyris-dev.yml`                 | Local development — includes `weaviate`        |

The `weaviate.yml` base service definition:

```yaml
services:
  weaviate:
    image: cr.weaviate.io/semitechnologies/weaviate:1.37.9
    command:
      - --host
      - 0.0.0.0
      - --port
      - "8001"
      - --scheme
      - http
    ports:
      - "${WEAVIATE_BIND_ADDRESS:-127.0.0.1}:${WEAVIATE_PORT:-8001}:8001"
      - "${WEAVIATE_BIND_ADDRESS:-127.0.0.1}:${WEAVIATE_GRPC_PORT:-50051}:50051"
    volumes:
      - ${WEAVIATE_VOLUME_MOUNT:-./.docker-data/weaviate-data}:/var/lib/weaviate
    restart: on-failure:3
    env_file:
      - ./weaviate/default.env
```

**`application.yml` — bundled Weaviate:**

```yaml
weaviate:
  host: "weaviate" # Docker service name, not localhost
  port: "8001"
  grpc_port: "50051"
  http_secure: false
  grpc_secure: false
```

:::warning
When running inside Docker Compose, set `weaviate.host` to `"weaviate"` (the Docker service name). The containers communicate over the internal `pyris` bridge network. Use `"localhost"` only for bare-metal local development (without Docker).
:::

The bundled service allows anonymous access. In local development, set
`WEAVIATE_BIND_ADDRESS=127.0.0.1` to publish both database ports on loopback.
For development with the app outside Docker, start the database from the Pyris
repository root.

```bash
WEAVIATE_BIND_ADDRESS=127.0.0.1 docker compose -f compose/weaviate.yml up -d
```

For production, follow the [deployment guide](./deployment.md#production-deployment) for
the profile with or without Nginx. The profiles in `compose/` publish the database ports on loopback by default.
Only change the bind address if you have restricted access to the selected interface.

### Mode 2: External Weaviate

Use this when Weaviate is managed separately (e.g., a dedicated VM, a managed cloud instance, or a shared server behind a reverse proxy). The `compose/pyris-production-external-weaviate.yml` profile starts Pyris and Nginx and uses the database defined in `application.yml`.

Prepare the Pyris configuration and add your Nginx certificate paths to
`docker.env`. Start the [external database profile](./deployment.md#option-3-external-weaviate-no-bundled-weaviate).

```bash
docker compose --env-file docker.env -f compose/pyris-production-external-weaviate.yml up -d
```

For an authenticated server that exposes REST and gRPC over TLS, configure
its hostname, ports, and API key in `application.yml`.

```yaml
weaviate:
  host: "weaviate.example.com"
  port: 443
  grpc_port: 50051
  http_secure: true
  grpc_secure: true
  api_key: "<your-weaviate-api-key>"
```

Pyris uses the same hostname for REST and gRPC. The proxy certificate must
cover that name. Keep the key in the protected configuration file and use the
[deployment checks](./deployment.md#verifying-the-deployment) from the Pyris host.

| Field         | Default     | Description                                                                |
| ------------- | ----------- | -------------------------------------------------------------------------- |
| `host`        | `localhost` | Weaviate hostname or IP                                                    |
| `port`        | `8001`      | Weaviate REST API port                                                     |
| `grpc_port`   | `50051`     | Weaviate gRPC port (used for efficient batch operations)                   |
| `http_secure` | `false`     | Set `true` when Weaviate is TLS-terminated (HTTPS)                         |
| `grpc_secure` | `false`     | Set `true` when gRPC uses TLS                                              |
| `api_key`     | _(empty)_   | Optional Weaviate API key (omit for anonymous access on internal networks) |

### Mode 3: Shared with Artemis

Use the external profile when Artemis global search and Pyris share a database.
Both services use the endpoint for their own collections. Follow the
[Artemis Weaviate guide](https://docs.artemis.cit.tum.de/admin/global-search-weaviate)
to set up Artemis, then use the external connection settings above for Pyris.

## Separate Weaviate server

### Ansible installation

The [Weaviate role in the Artemis Ansible collection](https://github.com/ls1intum/artemis-ansible-collection/tree/d1941eb/roles/weaviate)
sets up Weaviate with Traefik, TLS, API-key authentication and backups. Install
Docker and Compose on a host you control. Set your DNS name, API key and
Let's Encrypt email in your inventory. Budget resources for Weaviate,
Traefik and the role's additional Multi2vec-CLIP container.

Set the version explicitly for a new installation. This example uses the Weaviate
version in the Artemis Compose example. Keep the version already deployed at
an existing site until you have tested its upgrade.

```yaml
weaviate_build_version: "1.41.3"
weaviate_domain: "weaviate.example.com"
weaviate_api_key: "<your-weaviate-api-key>"
letsencrypt_email: "admin@example.com"
```

The role documents its own backup and restore scripts. Test a restore into
a separate instance before relying on the backup.

### Docker Compose installation

1. Copy the [Artemis Weaviate Compose example](https://github.com/ls1intum/Artemis/blob/459a0629c1f/deployment/docker/weaviate.yml)
   and its [environment file](https://github.com/ls1intum/Artemis/blob/459a0629c1f/deployment/docker/weaviate/default.env).
   Set `WEAVIATE_SERVER_VERSION=1.41.3` for this example and keep the data mount.
2. In your copy of the Compose file, publish the database ports only on loopback.
   Use `127.0.0.1:8001:8001` for REST and `127.0.0.1:50052:50051` for gRPC.
3. Disable anonymous access in the database environment. Enable API-key
   authentication and configure the users and keys in a protected environment
   file. See [Weaviate authentication](https://docs.weaviate.io/deploy/configuration/authentication).
4. Terminate TLS in your proxy. Forward HTTPS on port 443 to REST on
   `127.0.0.1:8001`, and forward TLS gRPC on port 50051 to the plaintext
   HTTP/2 upstream on `127.0.0.1:50052`. Serve both ports on the same hostname.
   Restrict the listeners to the networks that run Pyris and Artemis.
5. Connect Pyris using the TLS settings from [external Weaviate](#mode-2-external-weaviate).
   Include this database in your [backup and restore procedure](#backups).

## Configuration Reference

Full `application.yml` connection block (all fields):

```yaml
weaviate:
  host: "weaviate" # Use Docker service name in Docker Compose, hostname for external
  port: "8001" # REST API port
  grpc_port: "50051" # gRPC port
  http_secure: false # Set true for HTTPS-terminated external Weaviate
  grpc_secure: false # Set true for TLS-terminated gRPC
  # api_key: ""          # Optional: Weaviate API key for authenticated instances
```

## Weaviate Environment Variables

Weaviate's behavior is controlled by environment variables in `compose/weaviate/default.env`:

| Variable                                  | Value               | Description                                                |
| ----------------------------------------- | ------------------- | ---------------------------------------------------------- |
| `QUERY_DEFAULTS_LIMIT`                    | `25`                | Default result limit for queries                           |
| `AUTHENTICATION_ANONYMOUS_ACCESS_ENABLED` | `true`              | Allow unauthenticated access (safe on internal networks)   |
| `PERSISTENCE_DATA_PATH`                   | `/var/lib/weaviate` | Data storage path inside the container                     |
| `DEFAULT_VECTORIZER_MODULE`               | `none`              | No built-in vectorizer (Iris handles embedding externally) |
| `ENABLE_MODULES`                          | (empty)             | No additional Weaviate modules enabled                     |
| `CLUSTER_HOSTNAME`                        | `pyris`             | Cluster node name                                          |
| `LIMIT_RESOURCES`                         | `true`              | Enable resource limiting                                   |
| `DISK_USE_WARNING_PERCENTAGE`             | `80`                | Warn when disk usage exceeds 80%                           |
| `vectorCacheMaxObjects`                   | `1000000`           | Maximum objects in the vector cache                        |

## Collections

Iris automatically creates and manages Weaviate collections at startup. You do not need to manually create schemas. The following collections are used:

| Collection              | Purpose                                                                             |
| ----------------------- | ----------------------------------------------------------------------------------- |
| `Lectures`              | Lecture unit page chunks for RAG retrieval                                          |
| `LectureTranscriptions` | Lecture video transcription segments                                                |
| `LectureUnits`          | Lecture unit metadata                                                               |
| `LectureUnitSegments`   | Aggregated lecture segments with cross-references to transcriptions and page chunks |
| `Faqs`                  | Course FAQ entries                                                                  |

If a collection already exists when Iris starts, it is reused. If it does not exist, Iris creates it with the appropriate schema.

### Several Artemis instances on one Iris

Every lecture and FAQ row stores the base URL of the Artemis instance that wrote it, and Iris filters by it, so several Artemis instances can share one Iris and one Weaviate. The lecture collections store the base URL twice: in `base_url`, which older versions matched word by word (a filter for `https://artemis.example` also matched `https://artemis-test.artemis.example`), and in `base_url_exact`, which matches the whole value. After an upgrade, Iris fills `base_url_exact` on older rows in the background and switches each collection to exact matching once it is complete; until then, the old matching applies. The log names each collection it filled and the base URLs it found. If two stored base URLs differ only in case or a trailing slash, the collection keeps the old matching and the log says so. Run only one Iris against a shared Weaviate while it upgrades.

:::warning
Deleting Weaviate collections means losing all indexed content. Artemis's reconciliation notices the missing content through the [ingestion census](../developer/ingestion-reliability.md#census) and queues it again, but only at its paced rate, and lecture content of courses that ended before the Artemis ingestion window is not rebuilt. Do not delete collections unless you intend a full re-index.
:::

## Data Persistence

Weaviate stores its data at `/var/lib/weaviate` in the container. Pyris's bundled profiles default to a bind mount under `compose/`.

```
.docker-data/weaviate-data
```

You can override this with the `WEAVIATE_VOLUME_MOUNT` environment variable:

```bash
export WEAVIATE_VOLUME_MOUNT=/data/weaviate
```

:::danger
Losing the Weaviate data volume means losing all indexed lecture content and embeddings. Ensure this volume is backed up in production.
:::

## Backups

### Volume-Level Backups

For a single-node installation with a bind mount, stop Weaviate before copying
the data files. Run the stop and start commands with the same profile, environment
and project name used to deploy the service. In this example the host data
directory is `/data/weaviate`.

```bash
docker compose --env-file docker.env -f compose/pyris-production.yml stop weaviate
tar -C /data/weaviate -czf weaviate-backup-$(date +%Y%m%d).tar.gz .
docker compose --env-file docker.env -f compose/pyris-production.yml start weaviate
```

Keep a copy of the archive off the database host. To test recovery, extract the
archive into a separate empty directory, preserving the original file ownership
and permissions. Start a separate Weaviate using the saved version and cluster
name, with the restored directory as its data mount. Check the expected
collections and query known objects before pointing applications at the
recovered instance.

For a separate deployment with a Docker-managed volume, use the
[Weaviate backup and restore procedure](https://docs.weaviate.io/deploy/configuration/backups).
Store backups outside the source volume and verify a restore to an empty instance.

### Re-Indexing from Artemis

Since all content originates from Artemis, a full re-index is possible as an alternative to backups. Artemis compares the census of Iris with its database and queues missing lecture units and FAQs again on its own. This is slower than restoring a backup, and it only covers courses within the Artemis ingestion window (`artemis.iris.ingestion.course-window`, two years by default) and FAQs of courses with Iris enabled.

## Port Configuration

If you need to change the default ports (e.g., to avoid conflicts):

```bash
export WEAVIATE_PORT=9001        # REST API
export WEAVIATE_GRPC_PORT=50052  # gRPC
```

Update the ports in `application.yml` only if Pyris connects through the published host ports. Containers in the same stack use the original internal ports.

## Health Monitoring

Iris's health endpoint at `/api/v1/health/` includes a Weaviate connectivity check. If the Weaviate module reports `DOWN`, common causes include:

- Weaviate container is not running
- Incorrect `host`, `port`, or `grpc_port` in `application.yml`
- Network connectivity issues between the Iris and Weaviate containers

Check Weaviate's own logs for errors:

```bash
docker compose -f <compose-file> logs weaviate
```

For more details, see [Troubleshooting](./troubleshooting.md).

## Related

- **Want Artemis global search on this same Weaviate?** If you are running Mode 3 (shared instance), see the Artemis admin documentation for provisioning and configuring the Artemis side:
  [https://docs.artemis.cit.tum.de/admin/global-search-weaviate](https://docs.artemis.cit.tum.de/admin/global-search-weaviate)
