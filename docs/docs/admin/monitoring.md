---
title: Monitoring
---

# Monitoring

Check `GET /api/v1/health/` with the installation key in the `Authorization` header. The response includes `bootId`, `isHealthy` and the status of the pipelines and Weaviate. A changed boot ID identifies a new process. A vector database outage degrades retrieval while chat can remain available.

## Sentry

Set `SENTRY_DSN` to enable the Sentry client. A failed pipeline reports its name without the exception text or submitted body. The tag `run` has the same value as `run` in the log, where you find the cause. To trace pipeline durations, set `SENTRY_ENABLE_TRACING` to `"true"`. Tracing samples 1% in `staging` and all transactions in other environments. Optional settings include `SENTRY_SERVER_NAME`, `SENTRY_RELEASE` and `SENTRY_ATTACH_STACKTRACE`.

The service reads `env_vars` from the application settings before it initializes Sentry. For example, enter the following in a protected application file and supply the DSN for your project.

```yaml
env_vars:
  SENTRY_DSN: "https://<key>@<sentry-host>/<project-id>"
  SENTRY_ENVIRONMENT: "staging"
  SENTRY_ENABLE_TRACING: "true"
```

## Langfuse

Set the host and both keys in the application settings. Keep the keys out of Git.

```yaml
langfuse:
  enabled: true
  host: "https://cloud.langfuse.com"
  public_key: "<public-key>"
  secret_key: "<secret-key>"
```

Pyris sends its traces to the OpenTelemetry endpoint `/api/public/otel/v1/traces`. A self-hosted Langfuse must be version 3.22 or later. A generation records the model, duration and token counts. The exporter omits prompts, model output, course materials, raw run IDs and callback credentials. It uses a digest to correlate attempts for one run.

Delivery runs separately from the request. When the queue is full, Pyris drops the trace and logs a warning. If Langfuse rejects traces, the log names the cause once and says when delivery works again. A telemetry outage therefore does not block the response to Artemis.

## Logging

Read structured service logs with `docker compose -f compose/pyris-dev.yml logs -f pyris-app` for a local development stack. Every line of a pipeline run ends with `pipeline` and `run`. Search for the value of `run` to see one run without the lines of parallel runs. Langfuse uses the same value.

| Message                                                           | Meaning                                                                                                     |
| ----------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `Run finished`, `Run canceled`                                    | The end of a run with its duration and, for a lecture or FAQ, its ID.                                       |
| `Run failed`                                                      | `error` contains the message for Artemis and the causes behind it.                                          |
| `Model request failed, retrying`, `Model request failed`          | `error` contains the HTTP status and the error code of the provider. The text of the provider is left out.  |
| `HTTP request rejected`                                           | A request to the API with status 400 or higher and the reason, for example an unknown key.                  |
| `HTTP request`                                                    | An accepted request. Successful `GET` requests, such as health checks, are not logged.                      |
| `Artemis claim request failed`, `Artemis worker heartbeat failed` | Pyris does not reach this Artemis to fetch lectures. Only the first of several failures in a row is logged. |
| `Could not deliver Artemis update`                                | Artemis did not accept a status update of a run.                                                            |
| `Recovered from a panic`                                          | A programming error with its stack. The run fails, the service continues.                                   |

The last line of a run also names the language models that answered (`models`) and their total cost (`cost_usd`). `cost_usd` is missing if the cost of a call is unknown, for example because the price of the model is not configured. Embeddings, reranking and transcription are not included.

The log contains no prompts, answers or course material. It names a slide or lecture unit only by its number.

For a diagnostic dump of the Go goroutines, send `docker kill -s USR1 pyris-app` and read the container log.

## Watchdog

A model call has its own deadline. A normal timeout goes through the request retry policy. If the HTTP transport still has not returned 15 seconds after its context was canceled, the watchdog records a diagnostic dump, tries to notify active runs and exits. A production container with `restart: unless-stopped` starts again. A restart marker in the temporary directory suppresses a second automatic restart within 30 minutes. Recreating the container also replaces that directory.

Set `watchdog_enabled: false` in `application.yml` to turn off this check. For [Pushover](https://pushover.net/) notifications set `PYRIS_PUSHOVER_APP_TOKEN` and `PYRIS_PUSHOVER_USER_KEY`. The optional `PYRIS_ALERT_NAME` identifies the instance. Without these keys, the event is logged locally.

The production profile sets a memory limit with `PYRIS_MEMORY_LIMIT`. The default is `6g`. Check the host and container memory counters when a process exits without a watchdog message.
