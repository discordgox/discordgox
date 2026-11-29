package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// ReactionType selects standard vs super (burst) reactions.
type ReactionType uint8

const (
	// ReactionTypeNormal selects a standard message reaction.
	ReactionTypeNormal ReactionType = 0
	// ReactionTypeBurst selects a super (burst) message reaction.
	ReactionTypeBurst ReactionType = 1
)

// GetReactionsParams configures GET /channels/{channel.id}/messages/{message.id}/reactions/{emoji}.
type GetReactionsParams struct {
	Type  ReactionType
	After snowflake.ID
	Limit int
}

// GetReactions lists users who reacted with emoji on messageID.
func (c *Client) GetReactions(ctx context.Context, channelID, messageID snowflake.ID, emoji string, params GetReactionsParams, opts ...RequestOption) ([]types.UserData, error) {
	q := make(url.Values)
	q.Set("type", strconv.Itoa(int(params.Type)))
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return doVal[[]types.UserData](c, ctx, Request{
		Route: RouteMessageReactionsForEmoji(http.MethodGet, channelID, messageID, emoji),
		Query: q,
	}, opts...)
}

// DeleteUserReaction removes a specific user's reaction from messageID.
func (c *Client) DeleteUserReaction(ctx context.Context, channelID, messageID snowflake.ID, emoji string, userID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteMessageReactionUser(http.MethodDelete, channelID, messageID, emoji, userID)}, nil, opts...)
}

// DeleteAllReactions removes all reactions from messageID.
func (c *Client) DeleteAllReactions(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteMessageReactionsAll(channelID, messageID)}, nil, opts...)
}

// DeleteAllReactionsForEmoji removes all reactions for a single emoji on messageID.
func (c *Client) DeleteAllReactionsForEmoji(ctx context.Context, channelID, messageID snowflake.ID, emoji string, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteMessageReactionsForEmoji(http.MethodDelete, channelID, messageID, emoji)}, nil, opts...)
}

// GetPollAnswerVotersParams configures GET /channels/{channel.id}/polls/{message.id}/answers/{answer_id}.
type GetPollAnswerVotersParams struct {
	After snowflake.ID
	Limit int
}

// GetPollAnswerVoters fetches users who voted for answerID in a poll message.
func (c *Client) GetPollAnswerVoters(ctx context.Context, channelID, messageID snowflake.ID, answerID int, params GetPollAnswerVotersParams, opts ...RequestOption) (*types.PollAnswerVotersResponseData, error) {
	q := make(url.Values)
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return doPtr[types.PollAnswerVotersResponseData](c, ctx, Request{
		Route: RoutePollAnswerVoters(channelID, messageID, answerID),
		Query: q,
	}, opts...)
}
