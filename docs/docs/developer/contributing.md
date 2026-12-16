---
title: Contributing
---

# Contributing

Start with [local setup](./local-setup.md). Create a feature branch from `main` and submit a pull request against `main`. Use `feature/iris/<description>` for features and `bugfix/iris/<description>` for fixes.

## Code style

Format Go code with `gofmt` and run `go vet ./...`. Keep tests beside the implementation. For a change to the API, edit the [contract](./domain-models.md) and regenerate the bindings. Keep local settings and model credentials out of Git.

Install pre-commit as a standalone tool and run these checks in the repository root.

```bash
pre-commit install
pre-commit run --all-files
go test -race -cover ./...
```

For changes to the protocol, ingestion or the native classifier, run the [Docker compatibility tests](./testing.md#compatibility-tests). When you update the documentation, run `npm ci` and `npm run build` in `docs`.

## Pull requests

Use a concise imperative subject such as `Iris: Add competency extraction`. The corresponding pull request title is `` `Iris`: Add competency extraction ``. Explain the problem, how you changed the behavior and how reviewers can test it. Include a related issue when applicable.

## Development workflow

- [Adding a pipeline](./pipeline-system.md#creating-a-new-pipeline)
- [Adding a tool](./tools.md#creating-a-new-tool)
- [Model selection](./variant-system.md#model-selection)

For a new provider, add its settings and validation in `internal/config`, then implement the matching protocol in `internal/llm`. Use a local test server to check request bodies, cancellation, retry behavior and usage. Include an example without credentials in `llm_config.example.yml`.

## Reporting issues

Use [GitHub Issues](https://github.com/ls1intum/Pyris/issues). Include reproducible steps, the observed behavior and the version of each service. Remove keys, signed URLs, prompts and student data from logs before sharing them.
