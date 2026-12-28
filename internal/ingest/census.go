package ingest

// This file offers the census of package census.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/ingest/census"
)

// LectureCensus is [census.Reader.Lectures].
func (s *Service) LectureCensus(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error) {
	return (&census.Reader{Index: s.index()}).Lectures(ctx, baseURL, courseID)
}

// FAQCensus is [census.Reader.FAQs].
func (s *Service) FAQCensus(ctx context.Context, baseURL string) (api.FaqCensusDTO, error) {
	return (&census.Reader{Index: s.index()}).FAQs(ctx, baseURL)
}
