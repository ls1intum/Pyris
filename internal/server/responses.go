package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
)

func respondJSON(w http.ResponseWriter, status int, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		status = 500
		encoded = []byte(`{"detail":"Internal Server Error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}

func reject(w http.ResponseWriter, status int, detail any) {
	switch detail := detail.(type) {
	case string:
		noteReason(w, detail)
	case config.AdmissionError:
		noteReason(w, detail.Message)
	case *config.AdmissionError:
		noteReason(w, detail.Message)
	}
	respondJSON(w, status, map[string]any{"detail": detail})
}

func rejectInvalid(w http.ResponseWriter, message string) {
	noteReason(w, message)
	respondJSON(w, 422, api.ValidationError{StatusCode: 10422, Message: message})
}

func rejectParameters(w http.ResponseWriter, r *http.Request, err error) {
	var missing *api.RequiredParamError
	var malformed *api.InvalidParamFormatError
	switch {
	case errors.As(err, &missing):
		rejectInvalid(w, "query."+missing.ParamName+": Field required (missing)")
	case errors.As(err, &malformed):
		rejectInvalid(w, "path."+malformed.ParamName+": Input should be a valid integer (int_parsing)")
	default:
		rejectInvalid(w, "Invalid request parameter (value_error)")
	}
}

func noteReason(w http.ResponseWriter, reason string) {
	if recorder, ok := w.(*responseRecorder); ok {
		recorder.reason = reason
	}
}
