# syntax=docker/dockerfile:1
FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

# Download the Rust tokenizer and ONNX Runtime for the target platform.
# The static tokenizer is linked only into the build. The runtime needs
# libonnxruntime and the pinned model files, with no first-request downloads.
ARG TARGETARCH
RUN set -eu; \
    case "$TARGETARCH" in \
        amd64) ort=x64; tok_sha=72556cdca798dd4ea7cdaba308e5f0d68a8cb93b67c96edf485b7a0edd7b07f4; ort_sha=bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503 ;; \
        arm64) ort=aarch64; tok_sha=e96545ad05930c26f51f63d932ee6d3bbd32bbed149e102c5290d587a2293067; ort_sha=81a46251dd90da4122f4b9ceb4433f836fbc79ee1eddffca7c09033af81a1939 ;; \
        *) exit 1 ;; \
    esac; \
    curl -fsSL --retry 3 "https://github.com/daulet/tokenizers/releases/download/v1.27.0/libtokenizers.linux-$TARGETARCH.tar.gz" -o tokenizer.tar.gz; \
    echo "$tok_sha  tokenizer.tar.gz" | sha256sum -c -; \
    tar -xzf tokenizer.tar.gz -C /usr/local/lib libtokenizers.a; \
    curl -fsSL --retry 3 "https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-$ort-1.32.0.tgz" -o runtime.tgz; \
    echo "$ort_sha  runtime.tgz" | sha256sum -c -; \
    tar -xzf runtime.tgz --strip-components=2 -C /usr/local/lib "onnxruntime-linux-$ort-1.32.0/lib/libonnxruntime.so.1.32.0"

FROM build AS assets
WORKDIR /models
RUN curl -fsSL --retry 3 \
    https://huggingface.co/NayerKotry/iris-intent-classifier/resolve/78e40d217419313221831b0269ffa7c6c351b735/model_quantized.onnx \
    -o model_quantized.onnx && \
    echo "b84ee0d6cfb30dd87d077e88f23862ffb3c245770b129834b15a46388986b978  model_quantized.onnx" | sha256sum -c -
RUN curl -fsSL --retry 3 \
    https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2/resolve/e8f8c211226b894fcb81acc59f3b34ba3efd5f42/tokenizer.json \
    -o tokenizer.json && \
    echo "2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8  tokenizer.json" | sha256sum -c -
RUN set -eu; \
    case "$TARGETARCH" in \
        amd64) file=yt-dlp_linux; sha=57fb976d662123be366065e364f0f4a8924007c2988c7b1ca3b309201333cc7a ;; \
        arm64) file=yt-dlp_linux_aarch64; sha=13bfe554bc33a4c476a57f95484ddc3003a67d57381002ce2193005b84cbb81a ;; \
    esac; \
    curl -fsSL --retry 3 "https://github.com/yt-dlp/yt-dlp/releases/download/2026.12.12/$file" -o /usr/local/bin/yt-dlp; \
    echo "$sha  /usr/local/bin/yt-dlp" | sha256sum -c -; chmod 755 /usr/local/bin/yt-dlp
COPY models/global_search_intent/onnx/model_head.json models/global_search_intent/onnx/pooling_config.json ./

FROM build AS compile
ENV CGO_ENABLED=1 CGO_LDFLAGS=-L/usr/local/lib
COPY api ./api
COPY internal ./internal
COPY cmd ./cmd
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -tags=intent_onnx -trimpath -ldflags="-s -w" -o /usr/local/bin/pyris ./cmd/pyris

# The database tests run in a separate container with the same media tools
# and native libraries as the service. No test binaries ship in the image.
FROM compile AS test-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    mkdir /tests && go test -mod=readonly -tags=intent_onnx -race -cover -c -o /tests/ \
    ./internal/llm ./internal/pythontext ./internal/vector ./internal/ingest/... ./internal/search/...

# yt-dlp uses Deno to run its bundled JavaScript challenges.
FROM denoland/deno:bin-2.9.9@sha256:74bca2de49326b26819757c96ba4f88a1dc38e4e63e02793a34891a5f5e704b9 AS deno

FROM debian:trixie-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates ffmpeg mupdf-tools && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /usr/local/lib/libonnxruntime.so.1.32.0 /usr/local/lib/
COPY --from=assets /usr/local/bin/yt-dlp /usr/local/bin/
COPY --from=deno /deno /usr/local/bin/deno
COPY internal/language/LICENSE internal/language/NOTICE /usr/share/doc/pyris/language/
COPY --from=assets /models /app/models/global_search_intent/onnx
COPY --from=compile /usr/local/bin/pyris /usr/local/bin/
ENV INTENT_MODEL_DIR=/app/models/global_search_intent/onnx INTENT_ONNX_LIBRARY=/usr/local/lib/libonnxruntime.so.1.32.0 ORT_DISABLE_TELEMETRY=1

FROM runtime AS test
COPY --from=test-build /tests /tests

FROM runtime
ARG PYRIS_VERSION
ENV PYRIS_VERSION=$PYRIS_VERSION
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/pyris"]
