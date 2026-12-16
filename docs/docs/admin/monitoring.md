---
title: Monitoring
---

# Monitoring

Check `GET /api/v1/health/` with the installation key in the `Authorization` header. The response includes `bootId`, `isHealthy` and the status of the pipelines and Weaviate. A changed boot ID identifies a new process. A vector database outage degrades retrieval while chat can remain available.

## Sentry

Set `SENTRY_DSN` to enable the Sentry client. A failed pipeline reports its name without the exception text or submitted body. To trace pipeline durations, set `SENTRY_ENABLE_TRACING` to `"true"`. Tracing samples 1% in `staging` and all transactions in other environments. Optional settings include `SENTRY_SERVER_NAME`, `SENTRY_RELEASE` and `SENTRY_ATTACH_STACKTRACE`.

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

Pyris submits trace, span and generation events to `/api/public/ingestion`. A generation records the model, duration and token counts. The exporter omits prompts, model output, course materials, raw run IDs and callback credentials. It uses a digest to correlate attempts for one run.

Delivery runs separately from the request. When the queue is full, Pyris drops the trace and logs a warning. A telemetry outage therefore does not block the response to Artemis.

## Logging

Read structured service logs with `docker compose -f compose/pyris-dev.yml logs -f pyris-app` for a local development stack. The log shows when the HTTP listener starts and when the intent classifier finishes its first prediction. For a diagnostic dump of the Go goroutines, send `docker kill -s USR1 pyris-app` and read the container log.

## Watchdog

A model call has its own deadline. A normal timeout goes through the request retry policy. If the HTTP transport still has not returned 15 seconds after its context was canceled, the watchdog records a diagnostic dump, tries to notify active runs and exits. A production container with `restart: unless-stopped` starts again. A restart marker in the temporary directory suppresses a second automatic restart within 30 minutes. Recreating the container also replaces that directory.

Set `watchdog_enabled: false` in `application.yml` to turn off this check. For [Pushover](https://pushover.net/) notifications set `PYRIS_PUSHOVER_APP_TOKEN` and `PYRIS_PUSHOVER_USER_KEY`. The optional `PYRIS_ALERT_NAME` identifies the instance. Without these keys, the event is logged locally.

The production profile sets a memory limit with `PYRIS_MEMORY_LIMIT`. The default is `6g`. Check the host and container memory counters when a process exits without a watchdog message.
