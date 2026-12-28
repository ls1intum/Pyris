package job

import (
	"context"

	"github.com/ls1intum/Pyris/internal/callback"
)

const (
	WriteFailed = "VECTOR_STORE_WRITE_FAILED"
	PurgeFailed = "STALE_CONTENT_DELETE_FAILED"
	AuditFailed = "INGESTION_AUDIT_FAILED"
)

func Failure(ctx context.Context, code, message string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return callback.Failure(code, message, cause)
}
