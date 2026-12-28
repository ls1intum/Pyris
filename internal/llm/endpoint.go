package llm

import (
	"net/url"
	"os"
	"strings"
)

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
