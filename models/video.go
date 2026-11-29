// Package models / video.go contains pricing information for OpenAI video models.
package models

// PricePerSecond stores pricing data in USD per generated second indexed by the
// output resolution.
type PricePerSecond map[string]float64

// VideoData contains pricing of video generation models per rendered second.
var VideoData = map[string]PricePerSecond{}
