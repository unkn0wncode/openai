// Package models / pricing.go provides shared token usage and service-tier cost calculations.
package models

import (
	"errors"
	"fmt"
	"time"
)

// Usage contains the token counters shared by API resources.
type Usage struct {
	InputTokens        int `json:"input_tokens"`
	InputTokensDetails struct {
		CachedTokens            int `json:"cached_tokens"`
		CacheWriteTokens        int `json:"cache_write_tokens"`
		CacheWriteTokensDetails struct {
			TTL30mTokens int `json:"ttl_30m_tokens"`
			TTL12hTokens int `json:"ttl_12h_tokens"`
		} `json:"cache_write_tokens_details"`
	} `json:"input_tokens_details"`
	OutputTokens        int `json:"output_tokens"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	TotalTokens int `json:"total_tokens"`
}

// Pricing contains token rates and limits for one model. Its zero value has no
// pricing. Cost uses text token rates at Standard pricing unless ForTier selects another tier.
type Pricing struct {
	LimitContext int
	// LimitInput is the separate input-token ceiling when published. Zero means unspecified.
	LimitInput           int
	LimitOutput          int
	LongContextThreshold int
	// RegionalUplift is the additional fraction for regional processing. -1 means unavailable.
	RegionalUplift float64

	// Audio and Image contain catalog-only Standard modality rates. Nil means unavailable.
	// Cost does not use them; resource-specific usage is needed to price these modalities.
	Audio *ModalityPricing
	Image *ModalityPricing

	standard       *tierRates
	flex           *tierRates
	fast           *tierRates
	ultrafast      *tierRates
	ultrafastPromo *tierRates
	tier           string
}

// ModalityPricing contains Standard input, cached input and output rates in USD
// per million tokens for one modality. A rate of -1 means unavailable; zero means free.
// These catalog values do not provide a resource-specific usage or cost calculator.
type ModalityPricing struct {
	Input       float64
	CachedInput float64
	Output      float64
}

type tierRates struct {
	short tokenRates
	long  *tokenRates
}

// Rates are USD per million tokens. An unavailable rate is distinct from free.
type tokenRates struct {
	input, cachedInput, cacheWrite, output float64
}

const unavailableRate = -1

// GPT-6.2 Ultrafast promotional rates end at midnight Pacific on March 1, 2027.
// https://developers.openai.com/api/docs/pricing
var ultrafastPromoEnd = time.Date(2027, time.March, 1, 8, 0, 0, 0, time.UTC)

// ForTier returns pricing for the requested service tier. Empty and "default"
// select Standard pricing; "priority" is the former name of "fast". "auto"
// cannot be priced without knowing which tier actually served the request.
// Promotional rates are selected as of the time of this call.
func (p Pricing) ForTier(tier string) (Pricing, error) {
	return p.forTierAt(tier, time.Now())
}

func (p Pricing) forTierAt(tier string, at time.Time) (Pricing, error) {
	if p.standard == nil {
		return Pricing{}, errors.New("model pricing unavailable")
	}
	switch tier {
	case "", "default":
		p.tier = ""
	case "flex":
		if p.flex == nil {
			return Pricing{}, errors.New("flex pricing unavailable for model")
		}
		p.tier = "flex"
	case "fast", "priority":
		if p.fast == nil {
			return Pricing{}, errors.New("fast pricing unavailable for model")
		}
		p.tier = "fast"
	case "ultrafast":
		if p.ultrafast == nil {
			return Pricing{}, errors.New("ultrafast pricing unavailable for model")
		}
		p.tier = "ultrafast"
		if p.ultrafastPromo != nil && at.Before(ultrafastPromoEnd) {
			p.tier = "ultrafast-promo"
		}
	default:
		return Pricing{}, fmt.Errorf("pricing unavailable for service tier %q", tier)
	}
	return p, nil
}

// Cost delegates to the usage type so API resources can supply their own cost
// calculation. Unknown pricing always returns an error, including missing Data entries.
func (p Pricing) Cost(usage interface {
	Cost(Pricing) (float64, error)
},
) (float64, error) {
	if p.standard == nil {
		return 0, errors.New("model pricing unavailable")
	}
	if usage == nil {
		return 0, errors.New("token usage unavailable")
	}
	return usage.Cost(p)
}

// RegionalCost adds the regional processing uplift to cost for a region recorded from the API endpoint.
// On error, cost is returned unchanged as a subtotal.
// https://developers.openai.com/api/docs/pricing
// https://developers.openai.com/api/docs/guides/your-data#which-models-and-features-are-eligible-for-data-residency
func (p Pricing) RegionalCost(cost float64, region string) (float64, error) {
	if p.RegionalUplift == 0 {
		return cost, nil
	}
	switch region {
	case "global":
		return cost, nil
	case "us", "eu", "au", "ca", "jp", "in", "sg", "kr", "gb", "ae":
		if p.RegionalUplift != unavailableRate {
			return cost * (1 + p.RegionalUplift), nil
		}
	}
	return cost, fmt.Errorf("regional processing charges are unavailable for region %q", region)
}

// Cost returns the token-cost estimate in USD. A nonnil error means the returned
// amount is only the subtotal of priced tokens.
func (u *Usage) Cost(p Pricing) (float64, error) {
	if u == nil {
		return 0, errors.New("token usage unavailable")
	}
	if p.standard == nil {
		return 0, errors.New("model pricing unavailable")
	}
	writes12h := u.InputTokensDetails.CacheWriteTokensDetails.TTL12hTokens
	if u.InputTokens < 0 ||
		u.OutputTokens < 0 ||
		u.InputTokensDetails.CachedTokens < 0 ||
		u.InputTokensDetails.CacheWriteTokens < 0 ||
		writes12h < 0 || writes12h > u.InputTokensDetails.CacheWriteTokens {
		return 0, errors.New("invalid token counts")
	}
	tier := p.standard
	switch p.tier {
	case "flex":
		tier = p.flex
	case "fast":
		tier = p.fast
	case "ultrafast":
		tier = p.ultrafast
	case "ultrafast-promo":
		tier = p.ultrafastPromo
	}
	rates := &tier.short
	if p.LongContextThreshold != 0 && u.InputTokens > p.LongContextThreshold {
		if tier.long == nil {
			return 0, errors.New("long-context pricing unavailable for service tier")
		}
		rates = tier.long
	}
	// 12-hour writes cost 2.5x uncached input; other writes are 30-minute writes at rates.cacheWrite.
	// https://developers.openai.com/api/docs/guides/prompt-caching#cache-lifetime
	cacheWrite12h := float64(unavailableRate)
	if rates.input != unavailableRate && rates.cacheWrite != unavailableRate {
		cacheWrite12h = 2.5 * rates.input
	}
	uncachedInput := u.InputTokens - u.InputTokensDetails.CachedTokens - u.InputTokensDetails.CacheWriteTokens
	var cost float64
	var errs []error
	if uncachedInput < 0 {
		uncachedInput = 0
		errs = append(errs, errors.New("input token details exceed input tokens; uncached input was clamped to zero"))
	}
	for _, part := range []struct {
		name   string
		tokens int
		rate   float64
	}{
		{"input", uncachedInput, rates.input},
		{"cached input", u.InputTokensDetails.CachedTokens, rates.cachedInput},
		{"cache write", u.InputTokensDetails.CacheWriteTokens - writes12h, rates.cacheWrite},
		{"12-hour cache write", writes12h, cacheWrite12h},
		{"output", u.OutputTokens, rates.output},
	} {
		if part.tokens == 0 {
			continue
		}
		if part.rate == unavailableRate {
			errs = append(errs, fmt.Errorf("%s token pricing unavailable", part.name))
			continue
		}
		cost += float64(part.tokens) * part.rate / 1_000_000
	}
	return cost, errors.Join(errs...)
}
