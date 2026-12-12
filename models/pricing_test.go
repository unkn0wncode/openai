// Package models / pricing_test.go tests cost calculations with synthetic rates and checks catalog validity.
// All pricing tests must use only synthetic data not bound to any specific models from the catalog.
// Referring to any model data by name will create a test that breaks when the catalog changes.
package models

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func testPricing() Pricing {
	return Pricing{
		LongContextThreshold: 100,
		standard: &tierRates{
			short: tokenRates{input: 2, cachedInput: 0.5, cacheWrite: 3, output: 7},
			long:  &tokenRates{input: 11, cachedInput: 5, cacheWrite: 13, output: 17},
		},
		flex: &tierRates{
			short: tokenRates{input: 1, cachedInput: 0.25, cacheWrite: 2, output: 3},
			long:  &tokenRates{input: 4, cachedInput: 1, cacheWrite: 6, output: 8},
		},
		fast: &tierRates{
			short: tokenRates{input: 6, cachedInput: 2, cacheWrite: 10, output: 19},
			long:  &tokenRates{input: 20, cachedInput: 7, cacheWrite: 30, output: 50},
		},
		ultrafast: &tierRates{
			short: tokenRates{input: 18, cachedInput: 6, cacheWrite: 30, output: 60},
			long:  &tokenRates{input: 60, cachedInput: 20, cacheWrite: 90, output: 150},
		},
	}
}

func TestTokenCostComponents(t *testing.T) {
	for _, tt := range []struct {
		name                           string
		input, cached, written, output int
		want                           float64
	}{
		{"cached input", 10, 10, 0, 0, 0.000005},
		{"cache writes", 10, 0, 10, 0, 0.000030},
		{"output", 0, 0, 0, 10, 0.000070},
		{"mixed", 80, 20, 10, 5, 0.000175},
	} {
		t.Run(tt.name, func(t *testing.T) {
			u := &Usage{InputTokens: tt.input, OutputTokens: tt.output, TotalTokens: tt.input + tt.output}
			u.InputTokensDetails.CachedTokens = tt.cached
			u.InputTokensDetails.CacheWriteTokens = tt.written
			u.OutputTokensDetails.ReasoningTokens = tt.output
			got, err := testPricing().Cost(u)
			require.NoError(t, err)
			require.InDelta(t, tt.want, got, 1e-12)
		})
	}
}

// TestCacheWriteLifetimes checks the prompt caching guide's input-cost example with 30-minute and 12-hour writes.
// https://developers.openai.com/api/docs/guides/prompt-caching#monitor-cache-performance
func TestCacheWriteLifetimes(t *testing.T) {
	p := Pricing{standard: &tierRates{short: tokenRates{input: 1, cachedInput: 0.1, cacheWrite: 1.25, output: 0}}}
	u := &Usage{InputTokens: 12000}
	u.InputTokensDetails.CachedTokens = 4000
	u.InputTokensDetails.CacheWriteTokens = 7000
	u.InputTokensDetails.CacheWriteTokensDetails.TTL30mTokens = 3000
	u.InputTokensDetails.CacheWriteTokensDetails.TTL12hTokens = 4000
	got, err := p.Cost(u)
	require.NoError(t, err)
	require.InDelta(t, 0.01515, got, 1e-12)

	u.InputTokensDetails.CacheWriteTokensDetails.TTL12hTokens = 7001
	_, err = p.Cost(u)
	require.ErrorContains(t, err, "invalid token counts")

	u.InputTokensDetails.CacheWriteTokensDetails.TTL12hTokens = 4000
	p.standard.short.input = unavailableRate
	_, err = p.Cost(u)
	require.ErrorContains(t, err, "12-hour cache write token pricing unavailable")
}

func TestServiceTierCost(t *testing.T) {
	for _, tt := range []struct {
		tier                string
		shortWant, longWant float64
	}{
		{"default", 0.000175, 0.001305},
		{"flex", 0.000090, 0.000480},
		{"fast", 0.000535, 0.002490},
		{"ultrafast", 0.001620, 0.007450},
	} {
		t.Run(tt.tier, func(t *testing.T) {
			p, err := testPricing().ForTier(tt.tier)
			require.NoError(t, err)
			u := &Usage{InputTokens: 80, OutputTokens: 5}
			u.InputTokensDetails.CachedTokens = 20
			u.InputTokensDetails.CacheWriteTokens = 10
			got, err := p.Cost(u)
			require.NoError(t, err)
			require.InDelta(t, tt.shortWant, got, 1e-12)
			u.InputTokens = 120
			got, err = p.Cost(u)
			require.NoError(t, err)
			require.InDelta(t, tt.longWant, got, 1e-12)
		})
	}
}

func TestLongContextBoundary(t *testing.T) {
	for _, tt := range []struct {
		tier  string
		input int
		want  float64
	}{
		{"default", 100, 0.000215},
		{"default", 101, 0.001096},
		{"flex", 100, 0.000110},
		{"flex", 101, 0.000404},
		{"fast", 100, 0.000655},
		{"fast", 101, 0.002110},
		{"ultrafast", 100, 0.001980},
		{"ultrafast", 101, 0.006310},
	} {
		t.Run(tt.tier+"/"+strconv.Itoa(tt.input), func(t *testing.T) {
			p, err := testPricing().ForTier(tt.tier)
			require.NoError(t, err)
			u := &Usage{InputTokens: tt.input, OutputTokens: 5}
			u.InputTokensDetails.CachedTokens = 20
			u.InputTokensDetails.CacheWriteTokens = 10
			got, err := p.Cost(u)
			require.NoError(t, err)
			require.InDelta(t, tt.want, got, 1e-12)
		})
	}
	// Cached tokens still count toward the context threshold.
	u := &Usage{InputTokens: 101}
	u.InputTokensDetails.CachedTokens = 101
	got, err := testPricing().Cost(u)
	require.NoError(t, err)
	require.InDelta(t, 0.000505, got, 1e-12)
}

func TestUnavailablePricing(t *testing.T) {
	catalog := map[string]Pricing{"test-unpriced": {}}
	for _, model := range []string{"test-missing", "test-unpriced"} {
		got, err := catalog[model].Cost(&Usage{InputTokens: 10})
		require.Error(t, err, "model %q", model)
		require.Zero(t, got, "model %q", model)
	}
	for _, tier := range []string{"auto", "test-unknown-tier"} {
		_, err := testPricing().ForTier(tier)
		require.Error(t, err, "tier %q", tier)
	}
	p := testPricing()
	p.flex, p.fast, p.ultrafast = nil, nil, nil
	for _, tier := range []string{"flex", "fast", "priority", "ultrafast"} {
		_, err := p.ForTier(tier)
		require.Error(t, err, "tier %q", tier)
	}
	p = testPricing()
	p.fast.long = nil
	p, err := p.ForTier("fast")
	require.NoError(t, err)
	_, err = p.Cost(&Usage{InputTokens: 100})
	require.NoError(t, err)
	got, err := p.Cost(&Usage{InputTokens: 101})
	require.Error(t, err)
	require.Zero(t, got)
}

func TestMissingRatesRetainSubtotal(t *testing.T) {
	p := testPricing()
	p.standard.short.cachedInput = unavailableRate
	p.standard.short.cacheWrite = unavailableRate
	u := &Usage{InputTokens: 80, OutputTokens: 5}
	u.InputTokensDetails.CachedTokens = 20
	u.InputTokensDetails.CacheWriteTokens = 10
	u.InputTokensDetails.CacheWriteTokensDetails.TTL12hTokens = 5
	got, err := p.Cost(u)
	require.ErrorContains(t, err, "cached input")
	require.ErrorContains(t, err, "\ncache write token pricing unavailable")
	require.ErrorContains(t, err, "12-hour cache write token pricing unavailable")
	require.InDelta(t, 0.000135, got, 1e-12)
}

func TestUnavailableRegionalUpliftRetainsSubtotal(t *testing.T) {
	p := testPricing()
	p.RegionalUplift = unavailableRate
	const subtotal = 0.015

	got, err := p.RegionalCost(subtotal, "us")
	require.ErrorContains(t, err, "regional processing charges are unavailable")
	require.Equal(t, subtotal, got)

	got, err = p.RegionalCost(subtotal, "global")
	require.NoError(t, err)
	require.Equal(t, subtotal, got)
}

func TestCostClampsNegativeUncachedInput(t *testing.T) {
	u := &Usage{InputTokens: 10}
	u.InputTokensDetails.CachedTokens = 7
	u.InputTokensDetails.CacheWriteTokens = 6
	got, err := testPricing().Cost(u)
	require.ErrorContains(t, err, "uncached input was clamped to zero")
	require.InDelta(t, 0.0000215, got, 1e-12)
}

// There is no actual free model but we want to test the package API contract that distinguishes
// between nil and zero cost, preventing user from mistaking a pricing error for a real zero cost.
func TestNilVsFreeUsage(t *testing.T) {
	var usage *Usage
	_, err := testPricing().Cost(usage)
	require.Error(t, err)
	_, err = testPricing().Cost(nil)
	require.Error(t, err)
	got, err := testPricing().Cost(&Usage{})
	require.NoError(t, err)
	require.Zero(t, got)
}

func TestCatalogValidity(t *testing.T) {
	require.NotEmpty(t, Data)
	for _, id := range []string{Default, Latest, DefaultMini, DefaultNano} {
		require.Contains(t, Data, id)
	}
	for model, p := range Data {
		t.Run(model, func(t *testing.T) {
			if model != "" {
				require.NotNil(t, p.standard, "named catalog entries must have Standard pricing")
			}
			require.GreaterOrEqual(t, p.LimitContext, 0)
			require.GreaterOrEqual(t, p.LimitOutput, 0)
			require.GreaterOrEqual(t, p.LimitInput, 0)
			require.GreaterOrEqual(t, p.LongContextThreshold, 0)
			require.False(t, math.IsNaN(p.RegionalUplift) || math.IsInf(p.RegionalUplift, 0))
			require.True(t, p.RegionalUplift >= 0 || p.RegionalUplift == unavailableRate)
			for _, modality := range []*ModalityPricing{p.Audio, p.Image} {
				if modality == nil {
					continue
				}
				for _, rate := range []float64{modality.Input, modality.CachedInput, modality.Output} {
					require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
					require.True(t, rate >= 0 || rate == unavailableRate, "invalid modality rate %v", rate)
				}
			}
			for _, tier := range []*tierRates{p.standard, p.flex, p.fast, p.ultrafast, p.ultrafastPromo} {
				if tier == nil {
					continue
				}
				if tier.long != nil {
					require.Positive(t, p.LongContextThreshold)
				}
				for _, rates := range []*tokenRates{&tier.short, tier.long} {
					if rates == nil {
						continue
					}
					for _, rate := range []float64{rates.input, rates.cachedInput, rates.cacheWrite, rates.output} {
						require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
						require.True(t, rate >= 0 || rate == unavailableRate, "invalid rate %v", rate)
					}
				}
			}
		})
	}
}

// TestModalityCatalogValidity checks published catalog data without pinning model IDs or prices.
func TestModalityCatalogValidity(t *testing.T) {
	require.NotEmpty(t, ImageData)
	require.Contains(t, ImageData, DefaultImage)
	for model, p := range ImageData {
		t.Run("image/"+model, func(t *testing.T) {
			require.NotEmpty(t, model)
			for _, rate := range []float64{p.PriceInText, p.PriceInTextCached, p.PriceInImage, p.PriceInImageCached, p.PriceOut, p.PriceOutText} {
				require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
				require.True(t, rate >= 0 || rate == unavailableRate, "invalid image rate %v", rate)
			}
			for _, limit := range []int{p.LimitPrompt, p.LimitInImages, p.LimitInImageSize, p.LimitOutImages} {
				require.GreaterOrEqual(t, limit, 0)
			}
		})
	}
	for model, qualities := range PricePerImageData {
		t.Run("image estimate/"+model, func(t *testing.T) {
			require.Contains(t, ImageData, model)
			for quality, sizes := range qualities {
				require.NotEmpty(t, quality)
				for size, rate := range sizes {
					require.NotEmpty(t, size)
					require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
					require.GreaterOrEqual(t, rate, 0.0)
				}
			}
		})
	}
	require.NotEmpty(t, DataTTS)
	for model, p := range DataTTS {
		t.Run("speech/"+model, func(t *testing.T) {
			require.NotEmpty(t, model)
			for _, rate := range []float64{p.PricePerCharacter, p.PriceInText, p.PriceOutAudio, p.ApproxUSDPerMinute} {
				require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
				require.True(t, rate >= 0 || rate == unavailableRate, "invalid speech rate %v", rate)
			}
			require.GreaterOrEqual(t, p.LimitCharacters, 0)
			require.GreaterOrEqual(t, p.LimitInputTokens, 0)
		})
	}
	require.NotEmpty(t, DataRealtimeDuration)
	for model, p := range DataRealtimeDuration {
		t.Run("duration/"+model, func(t *testing.T) {
			require.NotEmpty(t, model)
			require.False(t, math.IsNaN(p.PricePerMinute) || math.IsInf(p.PricePerMinute, 0))
			require.GreaterOrEqual(t, p.PricePerMinute, 0.0)
			require.GreaterOrEqual(t, p.LimitContext, 0)
			require.GreaterOrEqual(t, p.LimitOutput, 0)
		})
	}

	for model, sizes := range VideoData {
		t.Run("video/"+model, func(t *testing.T) {
			require.NotEmpty(t, model)
			for size, rate := range sizes {
				require.NotEmpty(t, size)
				require.False(t, math.IsNaN(rate) || math.IsInf(rate, 0))
				require.GreaterOrEqual(t, rate, 0.0)
			}
		})
	}
}
