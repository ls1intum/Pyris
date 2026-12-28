package llm

import (
	"net/url"
	"os"
	"strings"
)

func endpoint(m Model, route string) string {
	switch {
	case m.Type == "ollama":
		return strings.TrimRight(m.Host, "/") + "/api/" + route
	case m.Type == "cohere_azure":
		return strings.TrimRight(m.Endpoint, "/") + "/v2/rerank"
	case m.Type == "vllm_rerank":
		return strings.TrimRight(m.BaseURL, "/") + "/" + strings.TrimLeft(m.RerankPath, "/")
	case strings.HasPrefix(m.Type, "azure_"):
		base := strings.TrimRight(m.Endpoint, "/") + "/openai/"
		if m.UseResponsesAPI {
			return base + "v1/" + route
		}
		return base + "deployments/" + url.PathEscape(m.AzureDeployment) + "/" + route + "?api-version=" + url.QueryEscape(m.APIVersion)
	default:
		base := m.BaseURL
		if base == "" {
			base = os.Getenv("OPENAI_BASE_URL")
		}
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return strings.TrimRight(base, "/") + "/" + route
	}
}
