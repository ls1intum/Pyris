---
title: Viewing context
---

# Viewing context

A chat can have both an active context, such as a lecture, and a viewing position inside its material. Artemis stores the active context with the session. It sends the current position with an individual request.

## The `context` field

`ChatPipelineExecutionDTO.context` is an optional list of objects. Their `type` determines the fields.

| Type           | Fields                        | Meaning                                             |
| -------------- | ----------------------------- | --------------------------------------------------- |
| `slides`       | `lectureUnitId`, `page`       | A PDF page, counting from 1                         |
| `video`        | `lectureUnitId`, `timestamp`  | A video position in seconds                         |
| `combinedView` | Optional `slides` and `video` | Slides and video from one unit in the combined view |

The decoder fills a missing `lectureUnitId` from the first combined view. The slides supply the unit ID when present. Otherwise the decoder uses the video.

## Resolving a position

`materialtools.ParseLectureView` separates pages and timestamps. `ContentAt` in `internal/search/lecture_positions.go` looks up the requested material, checking the installation, course, lecture, unit and visibility. Missing or hidden material cannot supply a position to the model.

`LectureView.DescribePositions` prepares the visible position labels for the [turn prompt](./prompts.md) and keeps the material in the run. The model calls `read_students_current_position` to read it. This lets a question about a slide use the exact page without adding its text to unrelated questions. As with ordinary retrieval, [citations](./citations.md#source-ids) must refer to material the model received.

## Going stale mid-run

Once Artemis confirms a [point-out command](./client-commands.md), the original position is stale. `LectureView.wasMoved` prevents a second jump and stops the tool from serving the original material as the current position. The next request can carry a fresh snapshot.

## The combined view

Only a combined view supports point-outs. The physical PDF index selects the slide to open. The printed number is the label the student sees. See [printed slide numbers](./rag-pipeline.md#printed-slide-numbers) for the distinction.

## Adding a context type

Add its discriminator and schema to `api/openapi.json`. Regenerate the bindings and update the matching Artemis record. Handle the new type in `ParseLectureView` and extend `ContentAt` if it needs a different lookup. Test a visible position, a hidden position and a unit owned by another installation.
