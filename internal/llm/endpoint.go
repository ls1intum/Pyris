package llm

// This file builds the addresses of the providers.

import (
	"net/url"
	"os"
	"strings"
)

// endpoint returns the complete URL for a route such as "chat/completions".
// Rerankers have a fixed path and ignore the route.
//
// The variable OPENAI_BASE_URL replaces the official address for OpenAI models
// without a base_url.
func endpoint(model Model, route string) string {
	switch {
	case model.Type == "ollama":
		return strings.TrimRight(model.Host, "/") + "/api/" + route
	case model.Type == "cohere_azure":
		return strings.TrimRight(model.Endpoint, "/") + "/v2/rerank"
	case model.Type == "vllm_rerank":
		return strings.TrimRight(model.BaseURL, "/") + "/" + strings.TrimLeft(model.RerankPath, "/")
	case strings.HasPrefix(model.Type, "azure_"):
		base := strings.TrimRight(model.Endpoint, "/") + "/openai/"
		if model.UseResponsesAPI {
			return base + "v1/" + route
		}
		return base + "deployments/" + url.PathEscape(model.AzureDeployment) + "/" + route + "?api-version=" + url.QueryEscape(model.APIVersion)
	default:
		base := model.BaseURL
		if base == "" {
			base = os.Getenv("OPENAI_BASE_URL")
		}
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return strings.TrimRight(base, "/") + "/" + route
	}
}
