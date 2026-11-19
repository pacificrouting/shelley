package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shelley.exe.dev/models"
	"shelley.exe.dev/models/modelsdev"
	"shelley.exe.dev/modelsources"
)

// An integration's models.json passes the upstream provider's own /v1/models
// object through, pricing included. These are the real Tinfoil rates.
const tinfoilCatalogJSON = `{
  "schema_version": 1,
  "models": [
    {
      "id": "tinfoil/deepseek-v4-1-flash",
      "native_id": "deepseek-v4-1-flash",
      "provider": "tinfoil",
      "apis": ["openai_responses"],
      "exe_dev": {"mode": "byok"},
      "upstream": {"pricing": {"inputTokenPricePer1M": 0.6, "cachedInputTokenPricePer1M": 0.01, "outputTokenPricePer1M": 1.45, "requestPrice": 0}}
    },
    {
      "id": "tinfoil/glm-5-3",
      "native_id": "glm-5-3",
      "provider": "tinfoil",
      "apis": ["openai_responses"],
      "exe_dev": {"mode": "byok"},
      "upstream": {"pricing": {"inputTokenPricePer1M": 1.8, "cachedInputTokenPricePer1M": 0.45, "outputTokenPricePer1M": 5.75, "requestPrice": 0}}
    },
    {
      "id": "tinfoil/unpriced-model",
      "native_id": "unpriced-model",
      "provider": "tinfoil",
      "apis": ["openai_responses"],
      "exe_dev": {"mode": "byok"}
    },
    {
      "id": "tinfoil/all-zero-pricing",
      "native_id": "all-zero-pricing",
      "provider": "tinfoil",
      "apis": ["openai_responses"],
      "exe_dev": {"mode": "byok"},
      "upstream": {"pricing": {"inputTokenPricePer1M": 0, "cachedInputTokenPricePer1M": 0, "outputTokenPricePer1M": 0, "requestPrice": 0}}
    }
  ]
}`

const tinfoilHost = "https://llm-tinfoil.int.exe.xyz"

func tinfoilServer(t *testing.T) *Server {
	t.Helper()
	var catalog struct {
		Models []modelsources.IntegrationModel `json:"models"`
	}
	if err := json.Unmarshal([]byte(tinfoilCatalogJSON), &catalog); err != nil {
		t.Fatal(err)
	}
	integration := &modelsources.LLMIntegrationConfig{
		Name:   "tinfoil",
		Host:   "llm-tinfoil.int.exe.xyz",
		URL:    tinfoilHost,
		Models: catalog.Models,
	}
	httpc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected LLM request while resolving pricing")
		return nil, nil
	})}
	built := modelsources.Build(nil, []modelsources.Source{modelsources.LLMIntegration(integration, "")}, httpc, nil)
	mgr, err := models.NewManager(&models.Config{Models: built})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return &Server{db: testDB(t), llmManager: mgr}
}

// The integration's own rate card wins over the models.dev snapshot, which
// prices the bare model names against unrelated catalogs (deepseek-v4-1-flash
// has no first-party entry at all, and kimi-k3 resolves to a reseller).
func TestLookupCostPrefersIntegrationPricing(t *testing.T) {
	s := tinfoilServer(t)
	cases := []struct {
		name, model, url string
		want             modelsdev.Cost
	}{
		{"published rate card", "deepseek-v4-1-flash", tinfoilHost + "/v1/responses", modelsdev.Cost{Input: 0.6, Output: 1.45, CacheRead: 0.01}},
		{"second model", "glm-5-3", tinfoilHost + "/v1/responses", modelsdev.Cost{Input: 1.8, Output: 5.75, CacheRead: 0.45}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, found := s.lookupCost(tc.url, tc.model)
			if !found {
				t.Fatalf("lookupCost(%q, %q) not found", tc.url, tc.model)
			}
			if got.Input != tc.want.Input || got.Output != tc.want.Output || got.CacheRead != tc.want.CacheRead {
				t.Errorf("lookupCost(%q, %q) = %+v, want %+v", tc.url, tc.model, got, tc.want)
			}
		})
	}
}

// Pricing published by one integration must not leak onto another endpoint
// serving the same wire model name.
func TestLookupCostIntegrationPricingIsEndpointScoped(t *testing.T) {
	s := tinfoilServer(t)
	got, found := s.lookupCost("https://llm.int.exe.xyz/v1/responses", "deepseek-v4-1-flash")
	if found {
		t.Fatalf("lookupCost at the gateway host = %+v, want fallback to models.dev (unknown)", got)
	}
}

// A source that publishes no rates (or only zeroes) must not be treated as
// free: the lookup falls through to models.dev instead.
func TestLookupCostIgnoresUnusableIntegrationPricing(t *testing.T) {
	s := tinfoilServer(t)
	for _, model := range []string{"unpriced-model", "all-zero-pricing"} {
		if got, found := s.lookupCost(tinfoilHost+"/v1/responses", model); found {
			t.Errorf("lookupCost(%q) = %+v, want not found", model, got)
		}
	}
}

func TestModelCostsHandlerReportsIntegrationPricing(t *testing.T) {
	s := tinfoilServer(t)
	body := `{"models":[{"model":"deepseek-v4-1-flash","url":"` + tinfoilHost + `/v1/responses"}]}`
	rec := httptest.NewRecorder()
	s.handleModelCosts(rec, httptest.NewRequest(http.MethodPost, "/api/model-costs", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Costs map[string]*modelsdev.Cost `json:"costs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	got := res.Costs["deepseek-v4-1-flash"]
	if got == nil || got.Input != 0.6 || got.Output != 1.45 || got.CacheRead != 0.01 {
		t.Fatalf("costs[deepseek-v4-1-flash] = %+v, want 0.6/1.45/0.01", got)
	}
}
