---
title: Artemis ecosystem
---

# Artemis ecosystem

## What is EduTelligence?

[EduTelligence](https://github.com/ls1intum/edutelligence) was the shared repository for several services that extend [Artemis](https://artemis.cit.tum.de). Pyris and Athena now have their own repositories. Artemis also runs in-process modules for features such as competency tracking.

## Service Overview

| Service    | Description                                                                       | Status                          |
| ---------- | --------------------------------------------------------------------------------- | ------------------------------- |
| **Iris**   | AI virtual tutor — chat orchestrator, retrieval-augmented prompts, session memory | Live                            |
| **Athena** | AI feedback service — automated exercise feedback generation                      | Live                            |
| **Atlas**  | Competency-based learning — learner profiles, recommendations                     | Live (server-side)              |
| **Logos**  | AI gateway — unified routing, metering, privacy controls                          | Implemented, not yet integrated |

## How Iris Connects to Other Services

### Artemis

Iris communicates with Artemis via REST API. Artemis sends chat requests, exercise context, and course metadata to Iris. Iris returns responses through status callbacks, enabling the streaming chat experience students see in the UI.

### Logos

Logos is an AI gateway for routing model requests, tracking usage, and applying privacy controls.

## Related Documentation

- [Athena documentation](https://ls1intum.github.io/Athena/) for the automated feedback service
- [AtlasML archive](https://github.com/ls1intum/atlas-ml-archive) — retired machine learning service
- [Historical EduTelligence documentation](https://github.com/ls1intum/edutelligence/tree/7fe1df7c3/iris/docs/docs)
- [Artemis GitHub](https://github.com/ls1intum/Artemis) — the core learning platform
