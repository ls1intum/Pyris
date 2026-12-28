package ingest

import (
	"context"

	"github.com/ls1intum/Pyris/internal/callback"
)

const (
	writeFailed = "VECTOR_STORE_WRITE_FAILED"
	purgeFailed = "STALE_CONTENT_DELETE_FAILED"
	auditFailed = "INGESTION_AUDIT_FAILED"
)

func stableFailure(ctx context.Context, code, message string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return callback.Failure(code, message, cause)
}
