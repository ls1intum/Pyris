package ingest

import (
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

type Service struct {
	cfg    *config.Config
	db     *vector.Client
	models models
	locks  keyedLocks
}

func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{cfg: cfg, db: db, models: models}
}
