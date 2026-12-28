---
title: Variant system
---

# Variant system

A feature is an operation exposed to Artemis. Its variants select how the operation runs. A role names one model call within a pipeline.

## Feature discovery

`internal/config/pipelines.go` lists the features, variants and their dependencies. Pyris resolves them when it constructs its registry. An authenticated `GET /api/v1/pipelines/CHAT/variants` lists the available chat variants. A known feature with an invalid configuration returns an empty list. An unknown feature returns HTTP 400.

The health response reports the number of configured features and the missing dependencies. A missing chat configuration makes the service unhealthy. A failed optional feature degrades its pipeline module.

## Model selection

The keys in `llm_configuration` are pipeline identifiers, variant identifiers and roles, in that order. The value of each role is an `id` in the model file. For example, these roles select separate chat models and one shared embedding model.

```yaml
llm_configuration:
  chat_pipeline:
    default:
      chat: { local: campus-chat, cloud: hosted-chat }
  faq_retrieval_pipeline:
    default:
      embedding: course-embedding
```

An omitted variant defaults to `default`. A role can also be fixed to a particular variant, as with the course and exercise interaction suggestions. A request for `LOCAL_AI` is rejected when `local_llm_enabled` is false. A single shared role ID applies to both selections, so check where every shared model runs before offering local processing.

## Creating a new variant

Add it to the owning feature and define the corresponding roles in the example and installation configurations. Include dependent pipelines that resolve to the same variant. Test discovery and admission for each supported selection and for an unknown variant. If Artemis offers the variant in its interface, update that selection there too.
