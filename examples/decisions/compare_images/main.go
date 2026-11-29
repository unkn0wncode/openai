package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"

	"github.com/unkn0wncode/openai"
	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	"github.com/unkn0wncode/openai/decisions"
	"github.com/unkn0wncode/openai/roles"
)

func main() {
	token := os.Getenv("OPENAI_API_KEY")
	if token == "" {
		panic("OPENAI_API_KEY not set")
	}
	client := openai.NewClient(token)

	reference := swatch(color.RGBA{R: 255, A: 255})
	candidate := swatch(color.RGBA{B: 255, A: 255})

	decision, err := client.Decisions.Send(context.Background(), &decisions.Request{
		Input: []any{output.Message{Role: roles.User, Content: []any{
			input.InputText{Text: "Here is the reference swatch:"},
			reference,
		}}},
		Questions: []decisions.Question{
			{
				Type:         decisions.QuestionTypePredicate,
				Name:         "reference_is_red",
				Instructions: "Is the reference swatch red?",
			},
			{
				Type:             decisions.QuestionTypePredicate,
				Name:             "same_color",
				Instructions:     "Is this candidate swatch the same color as the reference swatch?",
				InstructionParts: []any{candidate},
			},
		},
	})
	if err != nil {
		panic(err)
	}

	for _, answer := range decision.Answers {
		if answer.Type == decisions.AnswerTypeRefusal {
			fmt.Printf("%s: refused\n", answer.Name)
			continue
		}
		fmt.Printf("%s: probability %.2f\n", answer.Name, answer.Probability)
	}
}

// swatch creates a 64×64 PNG in memory so the example needs no image files or URLs.
func swatch(c color.Color) input.ImageBytes {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return input.ImageBytes{Data: buf.Bytes()}
}
