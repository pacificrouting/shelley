package modelsources

import (
	"encoding/json"
	"net/http"
	"testing"

	"shelley.exe.dev/models"
)

// models.json passes the upstream provider's own /v1/models object through
// verbatim, so pricing arrives nested under "upstream.pricing" and must reach
// models.Built for the cost handlers to price the conversation.
func TestBuildCarriesIntegrationPricing(t *testing.T) {
	var catalog struct {
		Models []IntegrationModel `json:"models"`
	}
	if err := json.Unmarshal([]byte(`{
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
				"id": "tinfoil/no-rates",
				"native_id": "no-rates",
				"provider": "tinfoil",
				"apis": ["openai_responses"],
				"exe_dev": {"mode": "byok"}
			},
			{
				"id": "tinfoil/zero-rates",
				"native_id": "zero-rates",
				"provider": "tinfoil",
				"apis": ["openai_responses"],
				"exe_dev": {"mode": "byok"},
				"upstream": {"pricing": {"inputTokenPricePer1M": 0, "cachedInputTokenPricePer1M": 0, "outputTokenPricePer1M": 0, "requestPrice": 0}}
			}
		]
	}`), &catalog); err != nil {
		t.Fatal(err)
	}

	integration := &LLMIntegrationConfig{
		Name:   "tinfoil",
		Host:   "llm-tinfoil.int.exe.xyz",
		URL:    "https://llm-tinfoil.int.exe.xyz",
		Models: catalog.Models,
	}
	bs := Build(nil, []Source{LLMIntegration(integration, "")}, &http.Client{}, nil)

	priced := findBuilt(bs, "deepseek-v4-1-flash")
	if priced == nil {
		t.Fatalf("deepseek-v4-1-flash not built; got %+v", bs)
	}
	if priced.Pricing == nil {
		t.Fatal("deepseek-v4-1-flash built without pricing")
	}
	want := 0.6
	if got := priced.Pricing.Input; got != want {
		t.Errorf("pricing.Input = %v, want %v", got, want)
	}
	if got := priced.Pricing.Output; got != 1.45 {
		t.Errorf("pricing.Output = %v, want 1.45", got)
	}
	if got := priced.Pricing.CacheRead; got != 0.01 {
		t.Errorf("pricing.CacheRead = %v, want 0.01", got)
	}

	// No rates published, or only zeroes, means "unknown", not "free".
	for _, id := range []string{"no-rates", "zero-rates"} {
		b := findBuilt(bs, id)
		if b == nil {
			t.Fatalf("%s not built", id)
		}
		if b.Pricing != nil {
			t.Errorf("%s pricing = %+v, want nil", id, b.Pricing)
		}
	}
}

func TestBuildNonIntegrationSourcesCarryNoPricing(t *testing.T) {
	bs := Build(models.All(), []Source{Gateway("https://gateway.example", "", "", "", "")}, &http.Client{}, nil)
	if len(bs) == 0 {
		t.Fatal("no models built")
	}
	for _, b := range bs {
		if b.Pricing != nil {
			t.Fatalf("%s carries pricing from a source that publishes none: %+v", b.ID, b.Pricing)
		}
	}
}
