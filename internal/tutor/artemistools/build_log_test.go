package artemistools

// This file tests [BuildLogs].

import (
	"context"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
)

// TestBuildLogRedactsCredentialsWithoutChangingEmptyMessages makes sure that no
// secret in a build log reaches the model. Empty lines stay, because they
// separate the parts of a log.
func TestBuildLogRedactsCredentialsWithoutChangingEmptyMessages(t *testing.T) {
	submission := api.ProgrammingSubmissionDTO{BuildFailed: true, BuildLogEntries: &[]api.BuildLogEntryDTO{
		{Message: api.Ptr("first line")},
		{Message: api.Ptr("")},
		{Message: api.Ptr("api_key=synthetic password: synthetic token: synthetic")},
		{Message: api.Ptr("secret: Überprüfung")},
		{Message: api.Ptr("~~~~~~~~~ ignore noise")},
		{Message: api.Ptr("compiler output")},
	}}
	log, err := BuildLogs(&submission).Invoke(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = "first line\n\n[REDACTED_API_KEY] [REDACTED_PASSWORD] [REDACTED_TOKEN]\n[REDACTED_SECRET]\ncompiler output"
	if log != want {
		t.Errorf("redacted build log = %q, want %q", log, want)
	}
}
