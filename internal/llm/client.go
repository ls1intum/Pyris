// Package llm adapts Pyris model roles to the configured provider protocols.
package llm

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

type Model = config.Model

type Role struct {
	Pipeline string
	Variant  string
	Name     string
	Local    bool
}

type Client struct {
	cfg  *config.Config
	http *http.Client
}

func New(cfg *config.Config, httpClient *http.Client) *Client {
	return &Client{cfg: cfg, http: httpClient}
}

func (c *Client) Resolve(role Role) (Model, error) {
	return c.cfg.ResolveModel(role.Pipeline, role.Variant, role.Name, role.Local)
}
