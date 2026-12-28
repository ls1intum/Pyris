// Package video creates the transcript of a lecture video.
//
// [Transcriber.EnsureTranscript] works in these steps:
//
//   - Download the video with FFmpeg, or with yt-dlp for YouTube.
//   - Cut the sound into pieces and let Whisper write down what is said.
//   - Let a vision model read the slide numbers from single frames, so that the
//     transcript can be connected to the slides.
//
// After the second and the third step, the transcript is sent to Artemis. If
// the job is interrupted, Artemis sends it with the next one, and the finished
// step is not repeated.
//
// Package ingest calls this package before all other steps. The result is
// written into the request, where package transcript reads it. The package does
// not access the database.
package video
