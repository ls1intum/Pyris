// Package language detects the language of a text and normalizes language
// codes.
//
// The detection is a port of the Python library langdetect, with its data. It
// works offline and needs no model. The port gives the same result as the
// original with a fixed seed, because the language of stored slides was
// detected with it.
//
// # How the detection works
//
// The library knows how often each sequence of one to three characters occurs
// in 55 languages. [NewSample] collects these sequences from a text.
// [Sample.Classify] picks some of them at random, multiplies their
// probabilities for each language, and stops as soon as one language is almost
// certain. It does this seven times and returns the average.
//
// Use [Detect] for a longer text of an unknown language. Use a [Sample] if only
// some languages are possible, which is more reliable for a short text.
//
// The package ingest uses it for slides, and tutor for the language of a reply.
// It imports nothing from this module. The files NOTICE and LICENSE belong to
// the bundled data.
package language
