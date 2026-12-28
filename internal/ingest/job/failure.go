package job

// This file contains the errors that Artemis shows and counts.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/callback"
)

// Codes that more than one step uses. Artemis stores them, so they must not
// change.
const (
	// WriteFailed means that new content could not be prepared or stored.
	WriteFailed = "VECTOR_STORE_WRITE_FAILED"
	// PurgeFailed means that old content could not be removed.
	PurgeFailed = "STALE_CONTENT_DELETE_FAILED"
	// AuditFailed means that stored content could not be read or is not as
	// expected.
	AuditFailed = "INGESTION_AUDIT_FAILED"
)

// Failure returns a [callback.Failure], unless ctx has ended. In this case, it
// returns the error of ctx: a canceled job has not failed.
//
// message is shown in Artemis. cause is only logged.
func Failure(ctx context.Context, code, message string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return callback.Failure(code, message, cause)
}
