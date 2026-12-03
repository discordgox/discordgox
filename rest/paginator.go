package rest

import (
	"context"
	"iter"
	"slices"

	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func paginateCursor[T any](
	ctx context.Context,
	initialCursor snowflake.ID,
	pageLimit int,
	fetch func(cursor snowflake.ID) ([]T, snowflake.ID, error),
) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		cursor := initialCursor
		for {
			if err := ctx.Err(); err != nil {
				var zero T
				yield(zero, err)
				return
			}
			items, nextCursor, err := fetch(cursor)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			if len(items) == 0 {
				return
			}
			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}
			if len(items) < pageLimit || nextCursor == 0 || nextCursor == cursor {
				return
			}
			cursor = nextCursor
		}
	}
}

func defaultLimit(limit, max int) int {
	if limit <= 0 || limit > max {
		return max
	}
	return limit
}

// PaginateMessages returns a Go iter.Seq2 iterator streaming messages from channelID.
// When params.After is set, pages advance forward in time; otherwise pages step backward via Before.
func (c *Client) PaginateMessages(ctx context.Context, channelID snowflake.ID, params GetMessagesParams, opts ...RequestOption) iter.Seq2[types.MessageData, error] {
	limit := defaultLimit(params.Limit, 100)
	if params.After != 0 {
		return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.MessageData, snowflake.ID, error) {
			p := GetMessagesParams{After: cursor, Limit: limit}
			items, err := c.GetMessages(ctx, channelID, p, opts...)
			if err != nil || len(items) == 0 {
				return items, 0, err
			}
			nextCursor := items[0].ID
			slices.Reverse(items)
			return items, nextCursor, nil
		})
	}
	return paginateCursor(ctx, params.Before, limit, func(cursor snowflake.ID) ([]types.MessageData, snowflake.ID, error) {
		p := GetMessagesParams{Before: cursor, Limit: limit}
		items, err := c.GetMessages(ctx, channelID, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		return items, items[len(items)-1].ID, nil
	})
}

// PaginateGuildMembers streams guild members in ascending User.ID order starting from params.After.
func (c *Client) PaginateGuildMembers(ctx context.Context, guildID snowflake.ID, params ListGuildMembersParams, opts ...RequestOption) iter.Seq2[types.MemberData, error] {
	limit := defaultLimit(params.Limit, 1000)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.MemberData, snowflake.ID, error) {
		p := ListGuildMembersParams{After: cursor, Limit: limit}
		items, err := c.ListGuildMembers(ctx, guildID, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		var next snowflake.ID
		if u := items[len(items)-1].User; u != nil {
			next = u.ID
		}
		return items, next, nil
	})
}

// PaginateGuildBans streams guild ban records in ascending (After) or descending (Before) User.ID order.
func (c *Client) PaginateGuildBans(ctx context.Context, guildID snowflake.ID, params GetGuildBansParams, opts ...RequestOption) iter.Seq2[types.GuildBanData, error] {
	limit := defaultLimit(params.Limit, 1000)
	useBefore := params.Before != 0 && params.After == 0
	initial := params.After
	if useBefore {
		initial = params.Before
	}
	return paginateCursor(ctx, initial, limit, func(cursor snowflake.ID) ([]types.GuildBanData, snowflake.ID, error) {
		p := GetGuildBansParams{Limit: limit}
		if useBefore {
			p.Before = cursor
		} else {
			p.After = cursor
		}
		items, err := c.GetGuildBans(ctx, guildID, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		if useBefore {
			nextCursor := items[0].User.ID
			slices.Reverse(items)
			return items, nextCursor, nil
		}
		return items, items[len(items)-1].User.ID, nil
	})
}

// PaginateAuditLog streams AuditLogEntryData items for guildID from newest to oldest.
func (c *Client) PaginateAuditLog(ctx context.Context, guildID snowflake.ID, params GetGuildAuditLogParams, opts ...RequestOption) iter.Seq2[types.AuditLogEntryData, error] {
	limit := defaultLimit(params.Limit, 100)
	return paginateCursor(ctx, params.Before, limit, func(cursor snowflake.ID) ([]types.AuditLogEntryData, snowflake.ID, error) {
		p := params
		p.Before = cursor
		p.Limit = limit
		logData, err := c.GetGuildAuditLog(ctx, guildID, p, opts...)
		if err != nil || logData == nil || len(logData.AuditLogEntries) == 0 {
			return nil, 0, err
		}
		entries := logData.AuditLogEntries
		return entries, entries[len(entries)-1].ID, nil
	})
}

// PaginateReactions streams users who reacted with emoji on messageID.
func (c *Client) PaginateReactions(ctx context.Context, channelID, messageID snowflake.ID, emoji string, params GetReactionsParams, opts ...RequestOption) iter.Seq2[types.UserData, error] {
	limit := defaultLimit(params.Limit, 100)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.UserData, snowflake.ID, error) {
		p := params
		p.After = cursor
		p.Limit = limit
		items, err := c.GetReactions(ctx, channelID, messageID, emoji, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		return items, items[len(items)-1].ID, nil
	})
}

// PaginatePollAnswerVoters streams users who voted for answerID on a poll message.
func (c *Client) PaginatePollAnswerVoters(ctx context.Context, channelID, messageID snowflake.ID, answerID int, params GetPollAnswerVotersParams, opts ...RequestOption) iter.Seq2[types.UserData, error] {
	limit := defaultLimit(params.Limit, 100)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.UserData, snowflake.ID, error) {
		p := GetPollAnswerVotersParams{After: cursor, Limit: limit}
		res, err := c.GetPollAnswerVoters(ctx, channelID, messageID, answerID, p, opts...)
		if err != nil || res == nil || len(res.Users) == 0 {
			return nil, 0, err
		}
		return res.Users, res.Users[len(res.Users)-1].ID, nil
	})
}

// PaginateScheduledEventUsers streams users interested in a guild scheduled event.
func (c *Client) PaginateScheduledEventUsers(ctx context.Context, guildID, eventID snowflake.ID, params GetScheduledEventUsersParams, opts ...RequestOption) iter.Seq2[types.ScheduledEventUserData, error] {
	limit := defaultLimit(params.Limit, 100)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.ScheduledEventUserData, snowflake.ID, error) {
		p := params
		p.After = cursor
		p.Limit = limit
		items, err := c.GetScheduledEventUsers(ctx, guildID, eventID, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		return items, items[len(items)-1].User.ID, nil
	})
}

// PaginateEntitlements streams application entitlements in ascending ID order.
func (c *Client) PaginateEntitlements(ctx context.Context, appID snowflake.ID, params ListEntitlementsParams, opts ...RequestOption) iter.Seq2[types.EntitlementData, error] {
	limit := defaultLimit(params.Limit, 100)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.EntitlementData, snowflake.ID, error) {
		p := params
		p.After = cursor
		p.Limit = limit
		items, err := c.ListEntitlements(ctx, appID, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		return items, items[len(items)-1].ID, nil
	})
}

// PaginateCurrentUserGuilds streams partial GuildData objects the authenticated user belongs to.
func (c *Client) PaginateCurrentUserGuilds(ctx context.Context, params GetCurrentUserGuildsParams, opts ...RequestOption) iter.Seq2[types.GuildData, error] {
	limit := defaultLimit(params.Limit, 200)
	return paginateCursor(ctx, params.After, limit, func(cursor snowflake.ID) ([]types.GuildData, snowflake.ID, error) {
		p := params
		p.After = cursor
		p.Limit = limit
		items, err := c.GetCurrentUserGuilds(ctx, p, opts...)
		if err != nil || len(items) == 0 {
			return items, 0, err
		}
		return items, items[len(items)-1].ID, nil
	})
}
