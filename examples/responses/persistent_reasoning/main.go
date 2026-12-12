package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/unkn0wncode/openai"
	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	"github.com/unkn0wncode/openai/models"
	"github.com/unkn0wncode/openai/responses"
	"github.com/unkn0wncode/openai/tools"
)

func main() {
	token := os.Getenv("OPENAI_API_KEY")
	if token == "" {
		panic("OPENAI_API_KEY not set")
	}
	client := openai.NewClient(token)
	if err := client.Tools().RegisterTool(tools.Tool{Type: "clock"}); err != nil {
		panic(err)
	}

	resp, err := client.Responses.Send(&responses.Request{
		Model:           models.GPT63Astra,
		Input:           "Check the hosted clock once, then propose a fair round-robin schedule for four teams. Verify that each pair meets exactly once.",
		Background:      true,
		MaxOutputTokens: 2048,
		Tools:           []string{"clock"},
		Reasoning: &responses.ReasoningConfig{Experimental: &input.ReasoningExperimental{
			Persistent: &input.PersistentReasoning{Deadline: "24h"},
		}},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println("Response:", resp.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	final, err := client.Responses.Poll(ctx, resp.ID, 2*time.Second)
	if err != nil {
		panic(err)
	}
	for _, item := range final.ParsedOutputs {
		if deadline, ok := item.(output.ReasoningDeadline); ok {
			fmt.Println("Deadline:", deadline.Deadline, deadline.Reason)
		}
	}
	fmt.Println(final.JoinedTexts())
}
