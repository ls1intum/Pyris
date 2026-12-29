//go:build !intent_onnx || !cgo

package intent

// This file replaces the model in a build without the native library.

import "errors"

// openModel always fails. [Classifier] then allows an answer for every search.
func openModel(_, _ string) (model, error) {
	return nil, errors.New("intent classifier requires a build with CGO_ENABLED=1 and -tags=intent_onnx")
}
