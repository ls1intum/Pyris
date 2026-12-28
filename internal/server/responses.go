package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
)

func respond(w http.ResponseWriter, status int, value any) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"detail":"Internal Server Error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func reject(w http.ResponseWriter, status int, detail any) {
	switch detail := detail.(type) {
	case string:
		explain(w, detail)
	case config.AdmissionError:
		explain(w, detail.Message)
	case *config.AdmissionError:
		explain(w, detail.Message)
	}
	respond(w, status, map[string]any{"detail": detail})
}

func invalid(w http.ResponseWriter, message string) {
	explain(w, message)
	respond(w, 422, api.ValidationError{StatusCode: 10422, Message: message})
}

func bindingError(w http.ResponseWriter, r *http.Request, err error) {
	var required *api.RequiredParamError
	var bad *api.InvalidParamFormatError
	switch {
	case errors.As(err, &required):
		invalid(w, "query."+required.ParamName+": Field required (missing)")
	case errors.As(err, &bad):
		invalid(w, "path."+bad.ParamName+": Input should be a valid integer (int_parsing)")
	default:
		invalid(w, "Invalid request parameter (value_error)")
	}
}

func explain(w http.ResponseWriter, reason string) {
	if out, ok := w.(*recorder); ok {
		out.reason = reason
	}
}
