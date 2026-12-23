---
title: Ingestion jobs
---

# Ingestion jobs

Artemis owns the queue. Pyris discovers each installation through its authenticated health check and claims jobs while it has capacity. See [ingestion reliability](./ingestion-reliability.md) for the claim payload, storage checks and census.

## Job identity

The worker tracks each lease by the announcing Artemis base URL and run ID. Older jobs can use the callback token as the ID. A lecture unit has a separate identity made from the exact installation URL, course ID, lecture ID and unit ID. The same numbers on two installations refer to different material.

## Supersession

`internal/worker/worker.go` reserves slots for a batch before validating the full payloads. Heartbeats can then renew or revoke jobs while the PDFs are decoded. When a valid replacement starts for the same unit, it cancels the previous run. A malformed claim with usable credentials reports failure to the authenticated upstream through a bounded queue. It never follows an unvalidated callback address.

## Cancellation

The run passes its context to model calls, media tools and database operations. A revoked worker stops sending updates for that lease. A lecture deletion also cancels active work for the affected units. The next valid run can reuse a transcription checkpoint that Artemis has acknowledged.

### The per-unit lock

`internal/ingest` serializes the final writes, metadata and visibility updates and deletes for the same unit. It releases the lock during expensive preparation, then reads the latest stored metadata again before committing the replacement. This lock belongs to one Pyris process. Artemis remains responsible for coordinating leases between workers.
