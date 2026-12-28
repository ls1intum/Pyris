// Package intent decides whether a global search needs an answer or only
// results.
//
// A user who types "Lecture 4" wants to open something. A user who types
// "explain recursion" wants an explanation. Only the second case is worth the
// time and the cost of a language model. A small classifier decides this on the
// server itself, without a call to a model provider.
//
// The classifier is a multilingual text encoder with a logistic regression on
// top, trained with SetFit. Its files are in models/global_search_intent and in
// the Docker image.
//
// # Two builds
//
// The encoder needs the native library ONNX Runtime. The file model_onnx.go is
// only compiled with the build tag "intent_onnx" and with cgo, as in the Docker
// image. An ordinary build uses model_without_onnx.go, which has no model.
// Every search then gets an answer.
//
// The package search uses the [Classifier]. The package imports nothing from
// this module.
package intent
