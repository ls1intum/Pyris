package ingest

import (
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
	"github.com/ls1intum/Pyris/internal/ingest/job"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

type Service struct {
	cfg    *config.Config
	db     *vector.Client
	models job.Models
	locks  keyedLocks
}

func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{cfg: cfg, db: db, models: models}
}

func (s *Service) index() courseindex.Store { return courseindex.Store{DB: s.db, Config: s.cfg} }
