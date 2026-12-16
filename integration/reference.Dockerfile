# Last Python server (8bc9473). Cache the tokenizer used by its pinned model
# at build time so the comparison can run on a network with no egress.
FROM ghcr.io/ls1intum/pyris@sha256:e2a0511e497c74c9e186da6c195b3daf4894272bd5b6dfd41a8596c4074db0ba
ENV HF_HUB_CACHE=/opt/hub HF_HUB_OFFLINE=1
RUN set -eu; \
    revision=e8f8c211226b894fcb81acc59f3b34ba3efd5f42; \
    dir="$HF_HUB_CACHE/models--sentence-transformers--paraphrase-multilingual-MiniLM-L12-v2/snapshots/$revision"; \
    mkdir -p "$dir"; cd "$dir"; \
    for file in tokenizer.json tokenizer_config.json special_tokens_map.json config.json; do \
        curl -fsSL --retry 3 "https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2/resolve/$revision/$file" -o "$file"; \
    done; \
    echo "2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8  tokenizer.json" | sha256sum -c -
