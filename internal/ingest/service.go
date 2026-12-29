package ingest

// This file contains the service.

import (
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

// Service writes and removes content. One service is used by all requests and
// jobs at the same time.
type Service struct {
	cfg    *config.Config
	db     *vector.Client
	models job.Models
	locks  keyedLocks
}

// New returns a service that keeps the content in database and uses models to
// read slides and videos and to write summaries. It does not open a connection.
func New(configuration *config.Config, database *vector.Client, models *llm.Client) *Service {
	return &Service{cfg: configuration, db: database, models: models}
}

// index returns the functions of package courseindex for this database. They
// find and replace the rows of a lecture unit or an FAQ.
func (s *Service) index() courseindex.Store { return courseindex.Store{DB: s.db, Config: s.cfg} }
