---
title: Testing
---

# Testing

## Go tests

From the repository root, run the unit tests and static checks.

```bash
go test -race -cover ./...
go vet ./...
go mod tidy -diff
go generate ./internal/api
git diff --exit-code -- internal/api/api.gen.go
pre-commit run --all-files
```

Tests live beside the package they exercise. Use `go test -run TestClaim -v ./internal/worker` to run the matching worker cases. Tests that need disposable databases or native model files run in the Docker stack below.

## Compatibility tests

The compatibility suite runs the Go image and a Python release pinned by digest against a shared Weaviate index. A local HTTP server supplies synthetic model responses, receives signed run callbacks and answers worker requests. The test network has no route to a live provider. Building the images requires access to the registries and model archives.

Run these commands from the repository root. The `--use-aliases` flag lets both services reach the test process by its Compose service name.

```bash
export COMPOSE_FILE=integration/compose.yml
export COMPOSE_PROJECT_NAME=pyris-compat
docker compose run --build --rm --use-aliases parity
docker compose run --build --rm checks
docker compose --profile checks down -v
```

Use the last command after a failure too. It removes the test containers and prediction fixtures. The tests publish no host ports.

The `parity` run compares the route surface, authentication, error locations, variants, final pipeline results, token charges and the requests that both services send to chat models. The model server in the test rejects message parts that OpenAI rejects, for both provider protocols. It checks ordered streaming updates and verifies lecture and FAQ records in both directions. It also checks deliberate differences, including the FAQ state endpoint and tutor requests without a chat mode.

The `checks` run compares token IDs, attention masks, numeric scores and decisions for the training corpus and additional Unicode cases. It runs the native Go tests with the race detector in the service image. Its separate disposable database is the only one used by the schema migration tests, which delete collections.

## Performance

Measure request decoding and variant discovery with `go test -bench=. -benchmem ./internal/api ./internal/server`. Compare repeated runs on the same hardware with the same workload.

To measure a census, start a separate, empty local Weaviate and point `APPLICATION_YML_PATH` at its configuration. Run `go run ./cmd/measure-census -help` to inspect the dataset and parallelism options. The command creates synthetic rows and compares the sequential and parallel results. It removes those rows unless you use `-keep`. Do not run it against an index you want to keep.
