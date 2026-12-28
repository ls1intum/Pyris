package llm

// This file contains the client and the name of a model role.

import (
	"net/http"

	"github.com/ls1intum/Pyris/internal/config"
)

// Model is the configuration of a model. The alias lets callers of this package
// work without an import of config.
type Model = config.Model

// Role names a task that the configuration assigns a model to.
type Role struct {
	// Pipeline, Variant and Name are the three levels of llm_configuration, for
	// example "chat_pipeline", "advanced" and "chat". An empty variant means
	// "default".
	Pipeline string
	Variant  string
	Name     string
	// Local is true if the user selected local models.
	Local bool
}

// Client calls the configured models. It has no state of its own and can be
// used by many goroutines.
type Client struct {
	cfg  *config.Config
	http *http.Client
}

// New returns a client that uses httpClient for every provider. The HTTP client
// must not have a timeout, because the time limits are different for each
// model.
func New(cfg *config.Config, httpClient *http.Client) *Client {
	return &Client{cfg: cfg, http: httpClient}
}

// Resolve returns the model for a role. Callers use it to adapt a prompt to the
// capabilities of the model.
func (c *Client) Resolve(role Role) (Model, error) {
	return c.cfg.ResolveModel(role.Pipeline, role.Variant, role.Name, role.Local)
}
