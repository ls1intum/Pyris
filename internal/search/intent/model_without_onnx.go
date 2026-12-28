//go:build !intent_onnx || !cgo

package intent

import "errors"

func openModel(_, _ string) (model, error) {
	return nil, errors.New("intent classifier requires a build with CGO_ENABLED=1 and -tags=intent_onnx")
}
