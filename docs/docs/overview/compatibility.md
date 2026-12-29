---
title: Compatibility
---

# Compatibility

## General Compatibility

Use the Pyris release listed for your Artemis version in the
[compatibility matrix in the Pyris README](https://github.com/ls1intum/Pyris#artemis-compatibility).
The Pyris team tests each standalone release with Artemis before adding it to the matrix.

## Version Compatibility Matrix

The [historical EduTelligence matrix](https://github.com/ls1intum/edutelligence/blob/7fe1df7c3/iris/docs/docs/overview/compatibility.md)
documents the shared releases. It includes EduTelligence 3.9.x for Artemis 10.9.x.

## Choosing an Image Tag

Set `PYRIS_DOCKER_TAG` to a published tag from `ghcr.io/ls1intum/pyris` for standalone builds.
For historical releases, set `PYRIS_IMAGE_REPOSITORY=ghcr.io/ls1intum/edutelligence/iris`
and use the matching EduTelligence tag. See [Deployment](../admin/deployment.md#docker-image).

## Requirements

| Requirement        | Details                                         |
| ------------------ | ----------------------------------------------- |
| **Go**             | Version in `go.mod` for development on the host |
| **Docker**         | Required for running Weaviate (vector database) |
| **LLM API access** | At least one supported LLM provider (see below) |

## Supported LLM Providers

| Provider         | Status       | Notes                                                                             |
| ---------------- | ------------ | --------------------------------------------------------------------------------- |
| **OpenAI**       | Recommended  | Best tested and most widely used in production                                    |
| **Azure OpenAI** | Supported    | Enterprise deployments with Azure compliance requirements                         |
| **Ollama**       | Experimental | Local model inference — useful for development and privacy-sensitive environments |

:::tip
For production deployments, OpenAI is the recommended provider. Azure OpenAI is a solid alternative for institutions that require Azure-based infrastructure. Ollama support is experimental and intended primarily for local development or research setups.
:::

## Deployment Options

Iris can be deployed in several ways:

- **Docker Compose** — simplest setup for development and small deployments
- **Kubernetes** — recommended for production environments
- **Local development** — run the Go service as described in [local setup](../developer/local-setup.md)

For detailed setup instructions, see the [Administrator Guide](/docs/admin/deployment).
