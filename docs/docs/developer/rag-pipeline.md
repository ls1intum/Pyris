---
title: RAG Pipeline
---

# RAG Pipeline

Iris uses retrieval-augmented generation (RAG) to ground lecture and FAQ responses in course content. This page describes Iris's content collections and processing.

Model roles, providers, and local/cloud selection belong in [LLM configuration](../admin/llm-configuration.md), the [variant system](./variant-system.md), and [developer configuration](./configuration.md), rather than this execution reference.

## Architecture overview

The RAG lifecycle has two separate phases:

```text
Ingestion: Artemis queue -> Iris ingestion worker (claim) -> Iris ingestion pipeline -> Iris Weaviate collections
Retrieval: search query written by the agent -> vector retrieval -> reranking -> agent tool result (with source ids) -> citations
```

Ingestion callbacks report processing state to Artemis. Chat and global search use the shared retrieval service in `internal/search` and carry the caller’s installation and course scope.

## Iris content collections

`internal/vector` initializes five Iris-specific collections. They are distinct from Artemis Global Search data.

| Collection              | Content                                                     |
| ----------------------- | ----------------------------------------------------------- |
| `Lectures`              | Page-level chunks extracted from lecture-unit PDF material. |
| `LectureTranscriptions` | Time-aware lecture transcription content.                   |
| `LectureUnitSegments`   | Segment-level slide/transcription material.                 |
| `LectureUnits`          | Lecture-unit metadata.                                      |
| `Faqs`                  | Course FAQ question-and-answer content.                     |

The collections retain course and lecture/unit metadata so ingestion, deletion, and retrieval can remain scoped to the requested content.

## Ingestion and deletion

### Lecture PDFs

`internal/ingest/lecture.go` coordinates preparation, writing and the final audit. Its PDF stage reuses complete page generations and processes changed decks with MuPDF.

For an updated attachment, `internal/ingest/slides` prepares the rows and `internal/ingest` writes them, in these steps.

1. decode the base64 PDF into a temporary file and open it with `mutool`;
2. extract page text and render relevant page imagery;
3. interpret visual content and merge it with the extracted text where applicable;
4. split the merged page content into chunks while retaining course, lecture, lecture-unit, page, URL, and attachment-version metadata;
5. generate embeddings and write the chunks to `Lectures` before the transcript and the summaries are prepared; and
6. remove the temporary file and report token/status updates through the ingestion callback.

MuPDF reports defects in a file but still returns the content it can read. Pyris uses that content and logs a warning. A file that MuPDF cannot open fails the run.

If the stored attachment version is already current, the pipeline can retain the existing chunks and restore display-page metadata instead of re-ingesting the PDF. Updated content is written as a new generation first and the previous rows are purged only once it is verified, so an interrupted run never leaves the unit empty; see [Ingestion reliability](./ingestion-reliability.md#writing-a-generation).

### Printed slide numbers

A slide has two numbers, and keeping them apart is a cross-cutting constraint rather than an ingestion detail:

| Number                          | Stored as             | Role                                                                                                            |
| ------------------------------- | --------------------- | --------------------------------------------------------------------------------------------------------------- |
| The slide's index in the deck   | `page_number`         | What Artemis navigates by — a citation's position and a point-out target. Internal; never shown to the student. |
| The number printed on the slide | `display_page_number` | What the student sees on the slide. The only page number the agent may name in an answer.                       |

They diverge for any deck with a title or agenda slide before printed page 1, which is most of them.

The printed number is read during ingestion. `interpretSlide` reads the vision response per page carrying the `academic_description` that is merged into the page text and the `display_page_number` visible on the slide, or `-1` when none is legible. Because vision reads each slide in isolation, a number can come back missing or simply wrong — a figure label or a "Lecture 6" footer read as the page number.

`reconcileDisplayNumbers` turns those independent reads into one consistent sequence:

1. **A dominant offset wins.** Printed numbers almost always track the physical index by a constant offset. When a strict majority of the legible reads agree on one offset, every page is snapped to it. That single step both fills the `-1` gaps and overrides the minority of misreads. Front-matter pages that snap to zero or below carry no printed number and are recorded as `-1`.
2. **Otherwise, gaps are interpolated.** With no majority — irregular or restarting numbering — the confident reads are trusted and only the `-1` gaps are filled from their nearest read neighbours.
3. **With nothing legible at all**, the sequential page number is used.

The reconciled list is written onto every page chunk and the matching unit segments, and is reported to Artemis as `displayPageNumbers` on the terminal ingestion status update, so both services describe a slide by the same number.

The formatting functions in `internal/search/citation/format.go` distinguish a printed number from a physical page index. A missing or non-positive display number is not a page label.

Retrieval results make the distinction explicit. A page chunk is rendered as `Page: N, point-out id: M`, a transcription segment as `Page: N` only (its `page_number` is the printed number read off the video frame, not a deck index), and a unit segment as `Page: N` with no handle of its own. The prompt instructs the agent accordingly: quote `Page`, pass `point-out id`, and never the other way round. See [client commands](./client-commands.md) and [viewing context](./viewing-context.md).

### Transcriptions and segments

`internal/ingest/transcript` groups timestamped transcription segments and splits long groups by topic. `internal/ingest/summary` combines matching transcripts with slide content. `internal/ingest` stores the transcript in `LectureTranscriptions` and the summaries in `LectureUnitSegments`.

`internal/ingest/video` creates transcriptions. The pipeline can generate a missing transcription, resume from a raw transcription, or ingest an already enriched transcription. It checkpoints raw and slide-aligned transcription data through the callback so Artemis can retain progress for retries, then ingests the resulting transcription and computes the lecture-unit summaries. Transcription-generation failures and later vector/PDF/summary failures are reported as distinct failure categories.

### FAQs and deletes

`internal/ingest/faq.go` writes and deletes FAQ records in `Faqs`. A record belongs to the exact installation URL, course and FAQ. The FAQ and lecture deletion webhooks run asynchronously and report their result to Artemis.

## Lecture retrieval

The chat, tutor suggestion and autonomous tutor tools call `RetrieveLecture` in `internal/search/lecture_retrieval.go` with a query written by the model. The retrieval stages are as follows.

1. resolve lecture-unit context and detect whether matching transcription data exists;
2. embed the search query once and reuse the vector across the retrieval stages;
3. retrieve page chunks, transcriptions, and lecture-unit segments in parallel;
4. fetch surrounding page/transcription content for matching segments and remove duplicates;
5. rerank applicable page and transcription results against the search query; and
6. assemble the typed `LectureContent` for the calling tool or agent.

Because the query embedding is reused, the lecture, segment, and transcription retrieval configurations must resolve to the same embedding model. The retrieval service checks that invariant before reusing the vector instead of silently searching incompatible vector spaces.

The parallel sources have different roles:

| Retriever            | Collection              | Result                          |
| -------------------- | ----------------------- | ------------------------------- |
| Page retrieval       | `Lectures`              | Page chunks and page context.   |
| Transcript retrieval | `LectureTranscriptions` | Matching transcription content. |
| Segment retrieval    | `LectureUnitSegments`   | Combined segment material.      |

Retrieval applies installation, course and any supplied lecture and unit restrictions together. While the exact URL index is being backfilled, a word-tokenized filter can return extra candidates. The service checks ownership again before it uses the content.

## FAQ retrieval and citations

`RetrieveFAQs` searches the `Faqs` collection of the course for the query the agent writes as the FAQ tool argument, without a rewrite step. Chat modes and tools decide whether FAQ retrieval is available for a particular request.

The retrieval tools give every slide chunk, transcript segment and FAQ they return a source id, and the chat agent cites what it uses while it answers. Turning the markers into citations is post-processing inside the chat pipeline, not an independently callable Artemis endpoint. The source ids, the cite block format and the labels are documented in [citations](./citations.md).

## Vector database lifecycle

`internal/vector` owns the shared HTTP and gRPC connections. Startup checks the schema in the background. Requests retry initialization on demand when the database was unavailable. Existing collections keep their data and receive missing fields as needed.

## Boundaries

- **Artemis Global Search** has its own authorization model and schemas. Iris's global-search answer path may retrieve lecture content, but it does not merge the two storage systems; see [Global search](./global-search.md).
- **Ingestion reliability**, meaning how a run writes, verifies and reports a unit, is described in [Ingestion reliability](./ingestion-reliability.md).
