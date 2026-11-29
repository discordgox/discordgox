package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func main() {
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN is required")
		os.Exit(1)
	}

	rawChannel := strings.TrimSpace(os.Getenv("CHANNEL_ID"))
	if rawChannel == "" {
		fmt.Fprintln(os.Stderr, "CHANNEL_ID is required")
		os.Exit(1)
	}
	channelID, err := snowflake.Parse(rawChannel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid CHANNEL_ID %q: %v\n", rawChannel, err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	client := rest.New(token, rest.WithLogger(logger))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ch, err := client.GetChannel(ctx, channelID)
	if err != nil {
		reportRESTError("GetChannel", err)
		os.Exit(1)
	}
	fmt.Printf("Channel %s (%s, type=%d)\n", ch.ID, ch.Name.ValueOr("(unnamed)"), ch.Type)

	count := 0
	for msg, err := range client.PaginateMessages(ctx, channelID, rest.GetMessagesParams{Limit: 10}) {
		if err != nil {
			reportRESTError("PaginateMessages", err)
			os.Exit(1)
		}
		author := "unknown"
		if msg.Author != nil {
			author = msg.Author.Username
		}
		fmt.Printf("- [%s] %s: %s\n", msg.ID, author, msg.Content)
		count++
		if count >= 25 {
			break
		}
	}
	fmt.Printf("Fetched %d message(s).\n", count)

	if os.Getenv("SEND_SAMPLE") == "1" {
		mb := builders.NewMessage().
			SetContent("Sample message with a black embed and file upload.").
			AddEmbeds(
				builders.NewEmbed().
					SetTitle("REST Example").
					SetDescription("Sent with rest.Client and builders.MessageBuilder.").
					SetColor(0x000000).
					SetTimestampNow(),
			).
			AddFile("hello.txt", []byte("Uploaded via discordgox/rest\n"))

		params, err := mb.Build()
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to validate sample message: %v\n", err)
			os.Exit(1)
		}
		sent, err := client.CreateMessage(ctx, channelID, params, rest.WithReason("discordgox rest example"))
		if err != nil {
			reportRESTError("CreateMessage", err)
			os.Exit(1)
		}
		fmt.Printf("Posted sample message %s\n", sent.ID)
	}
}

func reportRESTError(op string, err error) {
	switch {
	case errors.Is(err, types.ErrCodeMissingAccess):
		fmt.Fprintf(os.Stderr, "%s failed: missing channel access (%v)\n", op, err)
	case errors.Is(err, types.ErrCodeMissingPermissions):
		fmt.Fprintf(os.Stderr, "%s failed: missing permissions (%v)\n", op, err)
	default:
		fmt.Fprintf(os.Stderr, "%s failed: %v\n", op, err)
	}

	var apiErr *types.APIError
	if errors.As(err, &apiErr) {
		fmt.Fprintf(os.Stderr, "  http_status=%d code=%d\n", apiErr.HTTPStatus, apiErr.Code)
		for _, detail := range apiErr.FlattenErrors() {
			fmt.Fprintf(os.Stderr, "  detail: %s\n", detail)
		}
	}
}
