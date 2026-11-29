// Package input / input_test.go tests image encoding helpers.
package input

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestImageEncoding checks that image helpers send base64 data URLs labeled with the detected image type.
func TestImageEncoding(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n")
	b, err := json.Marshal(ImageBytes{Data: png, Detail: "low", PromptCacheBreakpoint: &PromptCacheBreakpoint{TTL: "12h"}})
	require.NoError(t, err)
	require.JSONEq(t, `{"type": "input_image", "image_url": "data:image/png;base64,iVBORw0KGgo=", "detail": "low", "prompt_cache_breakpoint": {"mode": "explicit", "ttl": "12h"}}`, string(b))

	_, err = json.Marshal(ImageBytes{Data: []byte("https://example.com/image.png")})
	require.ErrorContains(t, err, "non-image content type")

	// Longer than the decoded type-detection prefix.
	large := append(png, make([]byte, 1000)...)
	encoded := base64.StdEncoding.EncodeToString(large)
	fromBytes, err := json.Marshal(ImageBytes{Data: large, Detail: "high"})
	require.NoError(t, err)
	fromBase64, err := json.Marshal(Base64Image{Data: encoded, Detail: "high"})
	require.NoError(t, err)
	require.JSONEq(t, string(fromBytes), string(fromBase64))
	require.Contains(t, string(fromBase64), `"data:image/png;base64,`+encoded+`"`)

	fromDataURL, err := json.Marshal(Base64Image{Data: "data:image/jpeg;base64," + encoded, Detail: "high"})
	require.NoError(t, err)
	require.JSONEq(t, string(fromBytes), string(fromDataURL))
	declared, detected, err := Base64Image{Data: "data:image/jpeg;base64," + encoded}.MediaTypes()
	require.NoError(t, err)
	require.Equal(t, []string{"image/jpeg", "image/png"}, []string{declared, detected})
	declared, _, err = Base64Image{Data: encoded}.MediaTypes()
	require.NoError(t, err)
	require.Empty(t, declared)

	_, err = json.Marshal(Base64Image{Data: "data:image/png,%89PNG"})
	require.ErrorContains(t, err, "decode base64 image")
	_, err = json.Marshal(Base64Image{Data: base64.StdEncoding.EncodeToString([]byte("plain text"))})
	require.ErrorContains(t, err, "non-image content type")
}

// TestBase64ImagePreservesWrappedPayload checks that MIME detection tolerates line breaks without removing them from the wire payload.
func TestBase64ImagePreservesWrappedPayload(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 1000)...)
	encoded := base64.StdEncoding.EncodeToString(png)
	var lines []string
	for len(encoded) > 72 {
		lines = append(lines, encoded[:72])
		encoded = encoded[72:]
	}
	payload := strings.Join(append(lines, encoded), "\r\n")
	for _, tc := range []struct{ name, header, declared string }{
		{"plain base64", "", ""},
		{"data URL", "data:image/jpeg;base64,", "image/jpeg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := Base64Image{Data: tc.header + payload}
			declared, detected, err := img.MediaTypes()
			require.NoError(t, err)
			require.Equal(t, tc.declared, declared)
			require.Equal(t, "image/png", detected)

			b, err := json.Marshal(img)
			require.NoError(t, err)
			var wire InputImage
			require.NoError(t, json.Unmarshal(b, &wire))
			require.Equal(t, "data:image/png;base64,"+payload, wire.ImageURL)
		})
	}
}
