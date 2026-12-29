package ingest

// This file offers the census of package census.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/census"
)

// LectureCensus returns what is stored for each lecture unit of a course.
// Artemis asks for it over internal/server and compares it with its own data.
// The command measure-census measures how long it takes. See
// [census.Reader.Lectures].
func (s *Service) LectureCensus(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error) {
	return (&census.Reader{Index: s.index()}).Lectures(ctx, baseURL, courseID)
}

// FAQCensus returns which FAQs of an Artemis installation are stored. Artemis
// asks for it over internal/server. See [census.Reader.FAQs].
func (s *Service) FAQCensus(ctx context.Context, baseURL string) (api.FaqCensusDTO, error) {
	return (&census.Reader{Index: s.index()}).FAQs(ctx, baseURL)
}
