// Package rest implements a standalone, context-aware Discord REST API v10
// HTTP client with dynamic bucket hash rate limiting, multipart uploads, and CDN helpers.
package rest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/discordgox/discordgox/snowflake"
)

const (
	// DefaultAPIBaseURL is the production Discord REST API base URL.
	DefaultAPIBaseURL = "https://discord.com/api"
	// DefaultAPIVersion is the default Discord REST API version targeted by Client.
	DefaultAPIVersion = 10
	// DefaultCDNBaseURL is the production Discord CDN base URL for assets.
	DefaultCDNBaseURL = "https://cdn.discordapp.com"
	// DefaultMediaProxyURL is the production Discord media proxy base URL.
	DefaultMediaProxyURL = "https://media.discordapp.net"
)

// Route describes a Discord REST API endpoint and its normalized rate-limit metadata.
type Route struct {
	Method      string
	Path        string
	BucketRoute string
	MajorParam  string
	IsBurst     bool
}

// ParseRoute normalizes rawPath and method into a Route with major-parameter
// isolation, burst detection for interaction callbacks, and 14-day old-message
// deletion bucket separation.
func ParseRoute(method, rawPath string) Route {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}

	if !strings.HasPrefix(rawPath, "/") {
		rawPath = "/" + rawPath
	}

	cleanPath := rawPath
	if qIdx := strings.IndexByte(cleanPath, '?'); qIdx >= 0 {
		cleanPath = cleanPath[:qIdx]
	}

	if strings.HasPrefix(cleanPath, "/interactions/") && strings.HasSuffix(cleanPath, "/callback") {
		return Route{
			Method:      method,
			Path:        rawPath,
			BucketRoute: "/interactions/:id/:token/callback",
			MajorParam:  "burst",
			IsBurst:     true,
		}
	}

	trimmed := strings.TrimPrefix(cleanPath, "/")
	var parts []string
	if trimmed != "" {
		parts = strings.Split(trimmed, "/")
	}

	majorParam := "global"
	if len(parts) >= 2 {
		switch parts[0] {
		case "channels":
			majorParam = "channels:" + parts[1]
		case "guilds":
			if parts[1] != "templates" {
				majorParam = "guilds:" + parts[1]
			}
		case "webhooks":
			if len(parts) >= 3 && parts[2] != "" {
				majorParam = "webhooks:" + parts[1] + ":" + shortTokenHash(parts[2])
			} else {
				majorParam = "webhooks:" + parts[1]
			}
		}
	}

	normParts := make([]string, 0, len(parts))
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		if i > 0 && parts[i-1] == "reactions" {
			normParts = append(normParts, ":reaction")
			continue
		}
		if i > 0 && (parts[i-1] == "invites" || parts[i-1] == "templates") {
			normParts = append(normParts, ":code")
			continue
		}
		if (parts[0] == "webhooks" || parts[0] == "interactions") && i == 2 {
			normParts = append(normParts, ":token")
			continue
		}
		if isDigits(seg) {
			normParts = append(normParts, ":id")
			continue
		}
		normParts = append(normParts, seg)
	}

	bucketRoute := "/" + strings.Join(normParts, "/")

	// Discord separates deleting messages older than 14 days into a stricter bucket.
	if method == http.MethodDelete && bucketRoute == "/channels/:id/messages/:id" && len(parts) == 4 {
		if msgID, err := snowflake.Parse(parts[3]); err == nil && msgID != 0 {
			if time.Since(msgID.CreatedAt()) > 14*24*time.Hour {
				bucketRoute += "/delete-old"
			}
		}
	}

	return Route{
		Method:      method,
		Path:        rawPath,
		BucketRoute: bucketRoute,
		MajorParam:  majorParam,
	}
}

func shortTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:4])
}

func escapePathSegment(s string) string {
	switch s {
	case ".":
		return "%2E"
	case "..":
		return "%2E%2E"
	default:
		return url.PathEscape(s)
	}
}

func redactPath(raw string) string {
	path := raw
	query := ""
	if idx := strings.IndexByte(path, '?'); idx >= 0 {
		query = path[idx:]
		path = path[:idx]
	}
	trimmed := strings.TrimPrefix(path, "/")
	if trimmed == "" {
		return raw
	}
	parts := strings.Split(trimmed, "/")
	for i := 0; i+2 < len(parts); i++ {
		if (parts[i] == "webhooks" || parts[i] == "interactions") && isDigits(parts[i+1]) && parts[i+2] != "" {
			parts[i+2] = ":token"
		}
	}
	redacted := "/" + strings.Join(parts, "/")
	return redacted + query
}

func redactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return redactPath(raw)
	}
	u.RawPath = ""
	u.Path = redactPath(u.Path)
	return u.String()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// RouteGateway returns the route for GET /gateway.
func RouteGateway() Route {
	return ParseRoute(http.MethodGet, "/gateway")
}

// RouteGatewayBot returns the route for GET /gateway/bot.
func RouteGatewayBot() Route {
	return ParseRoute(http.MethodGet, "/gateway/bot")
}

// RouteCurrentUser returns the route for GET /users/@me.
func RouteCurrentUser() Route {
	return ParseRoute(http.MethodGet, "/users/@me")
}

// RouteModifyCurrentUser returns the route for PATCH /users/@me.
func RouteModifyCurrentUser() Route {
	return ParseRoute(http.MethodPatch, "/users/@me")
}

// RouteUser returns the route for GET /users/{user.id}.
func RouteUser(userID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/users/%s", userID))
}

// RouteCurrentUserGuilds returns the route for GET /users/@me/guilds.
func RouteCurrentUserGuilds() Route {
	return ParseRoute(http.MethodGet, "/users/@me/guilds")
}

// RouteCurrentUserGuildMember returns the route for GET /users/@me/guilds/{guild.id}/member.
func RouteCurrentUserGuildMember(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/users/@me/guilds/%s/member", guildID))
}

// RouteLeaveGuild returns the route for DELETE /users/@me/guilds/{guild.id}.
func RouteLeaveGuild(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodDelete, fmt.Sprintf("/users/@me/guilds/%s", guildID))
}

// RouteCurrentUserChannels returns the route for POST /users/@me/channels.
func RouteCurrentUserChannels() Route {
	return ParseRoute(http.MethodPost, "/users/@me/channels")
}

// RouteGuild returns the route for GET /guilds/{guild.id}.
func RouteGuild(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s", guildID))
}

// RouteModifyGuild returns the route for PATCH /guilds/{guild.id}.
func RouteModifyGuild(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPatch, fmt.Sprintf("/guilds/%s", guildID))
}

// RouteDeleteGuild returns the route for DELETE /guilds/{guild.id}.
func RouteDeleteGuild(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodDelete, fmt.Sprintf("/guilds/%s", guildID))
}

// RouteGuildPreview returns the route for GET /guilds/{guild.id}/preview.
func RouteGuildPreview(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/preview", guildID))
}

// RouteGuildChannels returns the route for GET /guilds/{guild.id}/channels.
func RouteGuildChannels(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/channels", guildID))
}

// RouteCreateGuildChannel returns the route for POST /guilds/{guild.id}/channels.
func RouteCreateGuildChannel(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/guilds/%s/channels", guildID))
}

// RouteModifyGuildChannelPositions returns the route for PATCH /guilds/{guild.id}/channels.
func RouteModifyGuildChannelPositions(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPatch, fmt.Sprintf("/guilds/%s/channels", guildID))
}

// RouteGuildVanityURL returns the route for GET /guilds/{guild.id}/vanity-url.
func RouteGuildVanityURL(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/vanity-url", guildID))
}

// RouteGuildWidgetSettings returns the route for {method} /guilds/{guild.id}/widget.
func RouteGuildWidgetSettings(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/widget", guildID))
}

// RouteGuildWidgetJSON returns the route for GET /guilds/{guild.id}/widget.json.
func RouteGuildWidgetJSON(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/widget.json", guildID))
}

// RouteGuildWelcomeScreen returns the route for {method} /guilds/{guild.id}/welcome-screen.
func RouteGuildWelcomeScreen(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/welcome-screen", guildID))
}

// RouteGuildOnboarding returns the route for {method} /guilds/{guild.id}/onboarding.
func RouteGuildOnboarding(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/onboarding", guildID))
}

// RouteGuildVoiceRegions returns the route for GET /guilds/{guild.id}/regions.
func RouteGuildVoiceRegions(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/regions", guildID))
}

// RouteListVoiceRegions returns the route for GET /voice/regions.
func RouteListVoiceRegions() Route {
	return ParseRoute(http.MethodGet, "/voice/regions")
}

// RouteGuildIntegrations returns the route for GET /guilds/{guild.id}/integrations.
func RouteGuildIntegrations(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/integrations", guildID))
}

// RouteGuildIntegration returns the route for {method} /guilds/{guild.id}/integrations/{integration.id}.
func RouteGuildIntegration(method string, guildID, integrationID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/integrations/%s", guildID, integrationID))
}

// RouteGuildPrune returns the route for {method} /guilds/{guild.id}/prune.
func RouteGuildPrune(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/prune", guildID))
}

// RouteGuildVoiceStateOwn returns the route for PATCH /guilds/{guild.id}/voice-states/@me.
func RouteGuildVoiceStateOwn(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPatch, fmt.Sprintf("/guilds/%s/voice-states/@me", guildID))
}

// RouteGuildVoiceStateUser returns the route for PATCH /guilds/{guild.id}/voice-states/{user.id}.
func RouteGuildVoiceStateUser(guildID, userID snowflake.ID) Route {
	return ParseRoute(http.MethodPatch, fmt.Sprintf("/guilds/%s/voice-states/%s", guildID, userID))
}

// RoutePublicGuildTemplate returns the route for {method} /guilds/templates/{template.code}.
func RoutePublicGuildTemplate(method string, code string) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/templates/%s", escapePathSegment(code)))
}

// RouteGuildTemplates returns the route for {method} /guilds/{guild.id}/templates.
func RouteGuildTemplates(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/templates", guildID))
}

// RouteGuildTemplate returns the route for {method} /guilds/{guild.id}/templates/{template.code}.
func RouteGuildTemplate(method string, guildID snowflake.ID, code string) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/templates/%s", guildID, escapePathSegment(code)))
}

// RouteGuildMembers returns the route for GET /guilds/{guild.id}/members.
func RouteGuildMembers(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/members", guildID))
}

// RouteGuildMembersSearch returns the route for GET /guilds/{guild.id}/members/search.
func RouteGuildMembersSearch(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/members/search", guildID))
}

// RouteGuildMember returns the route for {method} /guilds/{guild.id}/members/{user.id}.
func RouteGuildMember(method string, guildID, userID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/members/%s", guildID, userID))
}

// RouteModifyCurrentMember returns the route for PATCH /guilds/{guild.id}/members/@me.
func RouteModifyCurrentMember(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPatch, fmt.Sprintf("/guilds/%s/members/@me", guildID))
}

// RouteGuildMemberRole returns the route for {method} /guilds/{guild.id}/members/{user.id}/roles/{role.id}.
func RouteGuildMemberRole(method string, guildID, userID, roleID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/members/%s/roles/%s", guildID, userID, roleID))
}

// RouteGuildBans returns the route for GET /guilds/{guild.id}/bans.
func RouteGuildBans(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/bans", guildID))
}

// RouteGuildBan returns the route for {method} /guilds/{guild.id}/bans/{user.id}.
func RouteGuildBan(method string, guildID, userID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/bans/%s", guildID, userID))
}

// RouteGuildBulkBan returns the route for POST /guilds/{guild.id}/bulk-ban.
func RouteGuildBulkBan(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/guilds/%s/bulk-ban", guildID))
}

// RouteGuildRoles returns the route for {method} /guilds/{guild.id}/roles.
func RouteGuildRoles(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/roles", guildID))
}

// RouteGuildRole returns the route for {method} /guilds/{guild.id}/roles/{role.id}.
func RouteGuildRole(method string, guildID, roleID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/roles/%s", guildID, roleID))
}

// RouteGuildRoleMemberCounts returns the route for GET /guilds/{guild.id}/roles/member-counts.
func RouteGuildRoleMemberCounts(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/roles/member-counts", guildID))
}

// RouteChannel returns the route for {method} /channels/{channel.id}.
func RouteChannel(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s", channelID))
}

// RouteChannelPermission returns the route for {method} /channels/{channel.id}/permissions/{overwrite.id}.
func RouteChannelPermission(method string, channelID, overwriteID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/permissions/%s", channelID, overwriteID))
}

// RouteChannelFollowers returns the route for POST /channels/{channel.id}/followers.
func RouteChannelFollowers(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/followers", channelID))
}

// RouteChannelTyping returns the route for POST /channels/{channel.id}/typing.
func RouteChannelTyping(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/typing", channelID))
}

// RouteChannelPins returns the route for GET /channels/{channel.id}/pins.
func RouteChannelPins(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/pins", channelID))
}

// RouteChannelPin returns the route for {method} /channels/{channel.id}/pins/{message.id}.
func RouteChannelPin(method string, channelID, messageID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/pins/%s", channelID, messageID))
}

// RouteChannelMessages returns the route for {method} /channels/{channel.id}/messages.
func RouteChannelMessages(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/messages", channelID))
}

// RouteChannelMessage returns the route for {method} /channels/{channel.id}/messages/{message.id}.
func RouteChannelMessage(method string, channelID, messageID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/messages/%s", channelID, messageID))
}

// RouteChannelMessageCrosspost returns the route for POST /channels/{channel.id}/messages/{message.id}/crosspost.
func RouteChannelMessageCrosspost(channelID, messageID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/messages/%s/crosspost", channelID, messageID))
}

// RouteChannelMessagesBulkDelete returns the route for POST /channels/{channel.id}/messages/bulk-delete.
func RouteChannelMessagesBulkDelete(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/messages/bulk-delete", channelID))
}

// RouteChannelMessageThreads returns the route for POST /channels/{channel.id}/messages/{message.id}/threads.
func RouteChannelMessageThreads(channelID, messageID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/messages/%s/threads", channelID, messageID))
}

// RouteChannelThreads returns the route for POST /channels/{channel.id}/threads.
func RouteChannelThreads(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/threads", channelID))
}

// RouteThreadMemberOwn returns the route for {method} /channels/{channel.id}/thread-members/@me.
func RouteThreadMemberOwn(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/thread-members/@me", channelID))
}

// RouteThreadMember returns the route for {method} /channels/{channel.id}/thread-members/{user.id}.
func RouteThreadMember(method string, channelID, userID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/thread-members/%s", channelID, userID))
}

// RouteThreadMembers returns the route for GET /channels/{channel.id}/thread-members.
func RouteThreadMembers(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/thread-members", channelID))
}

// RouteGuildActiveThreads returns the route for GET /guilds/{guild.id}/threads/active.
func RouteGuildActiveThreads(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/threads/active", guildID))
}

// RouteChannelPublicArchivedThreads returns the route for GET /channels/{channel.id}/threads/archived/public.
func RouteChannelPublicArchivedThreads(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/threads/archived/public", channelID))
}

// RouteChannelPrivateArchivedThreads returns the route for GET /channels/{channel.id}/threads/archived/private.
func RouteChannelPrivateArchivedThreads(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/threads/archived/private", channelID))
}

// RouteChannelJoinedPrivateArchivedThreads returns the route for GET /channels/{channel.id}/users/@me/threads/archived/private.
func RouteChannelJoinedPrivateArchivedThreads(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/users/@me/threads/archived/private", channelID))
}

// RouteMessageReactionOwn returns the route for {method} /channels/{channel.id}/messages/{message.id}/reactions/{emoji}/@me.
func RouteMessageReactionOwn(method string, channelID, messageID snowflake.ID, emoji string) Route {
	escaped := escapePathSegment(emoji)
	return ParseRoute(method, fmt.Sprintf("/channels/%s/messages/%s/reactions/%s/@me", channelID, messageID, escaped))
}

// RouteMessageReactionUser returns the route for {method} /channels/{channel.id}/messages/{message.id}/reactions/{emoji}/{user.id}.
func RouteMessageReactionUser(method string, channelID, messageID snowflake.ID, emoji string, userID snowflake.ID) Route {
	escaped := escapePathSegment(emoji)
	return ParseRoute(method, fmt.Sprintf("/channels/%s/messages/%s/reactions/%s/%s", channelID, messageID, escaped, userID))
}

// RouteMessageReactionsForEmoji returns the route for {method} /channels/{channel.id}/messages/{message.id}/reactions/{emoji}.
func RouteMessageReactionsForEmoji(method string, channelID, messageID snowflake.ID, emoji string) Route {
	escaped := escapePathSegment(emoji)
	return ParseRoute(method, fmt.Sprintf("/channels/%s/messages/%s/reactions/%s", channelID, messageID, escaped))
}

// RouteMessageReactionsAll returns the route for DELETE /channels/{channel.id}/messages/{message.id}/reactions.
func RouteMessageReactionsAll(channelID, messageID snowflake.ID) Route {
	return ParseRoute(http.MethodDelete, fmt.Sprintf("/channels/%s/messages/%s/reactions", channelID, messageID))
}

// RoutePollExpire returns the route for POST /channels/{channel.id}/polls/{message.id}/expire.
func RoutePollExpire(channelID, messageID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/polls/%s/expire", channelID, messageID))
}

// RoutePollAnswerVoters returns the route for GET /channels/{channel.id}/polls/{message.id}/answers/{answer_id}.
func RoutePollAnswerVoters(channelID, messageID snowflake.ID, answerID int) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/channels/%s/polls/%s/answers/%s", channelID, messageID, strconv.Itoa(answerID)))
}

// RouteChannelWebhooks returns the route for {method} /channels/{channel.id}/webhooks.
func RouteChannelWebhooks(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/webhooks", channelID))
}

// RouteGuildWebhooks returns the route for GET /guilds/{guild.id}/webhooks.
func RouteGuildWebhooks(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/webhooks", guildID))
}

// RouteWebhook returns the route for {method} /webhooks/{webhook.id}.
func RouteWebhook(method string, webhookID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/webhooks/%s", webhookID))
}

// RouteWebhookWithToken returns the route for {method} /webhooks/{webhook.id}/{webhook.token}.
func RouteWebhookWithToken(method string, webhookID snowflake.ID, token string) Route {
	return ParseRoute(method, fmt.Sprintf("/webhooks/%s/%s", webhookID, escapePathSegment(token)))
}

// RouteWebhookExecute returns the route for POST /webhooks/{webhook.id}/{webhook.token}.
func RouteWebhookExecute(webhookOrAppID snowflake.ID, token string) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/webhooks/%s/%s", webhookOrAppID, escapePathSegment(token)))
}

// RouteWebhookMessage returns the route for {method} /webhooks/{webhook.id}/{webhook.token}/messages/{message.id}.
func RouteWebhookMessage(method string, webhookOrAppID snowflake.ID, token, messageID string) Route {
	escapedMsgID := "@original"
	if messageID != "@original" {
		escapedMsgID = escapePathSegment(messageID)
	}
	return ParseRoute(method, fmt.Sprintf("/webhooks/%s/%s/messages/%s", webhookOrAppID, escapePathSegment(token), escapedMsgID))
}

// RouteInvite returns the route for {method} /invites/{invite.code}.
func RouteInvite(method string, code string) Route {
	return ParseRoute(method, fmt.Sprintf("/invites/%s", escapePathSegment(code)))
}

// RouteChannelInvites returns the route for {method} /channels/{channel.id}/invites.
func RouteChannelInvites(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/channels/%s/invites", channelID))
}

// RouteGuildInvites returns the route for GET /guilds/{guild.id}/invites.
func RouteGuildInvites(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/invites", guildID))
}

// RouteGuildAuditLog returns the route for GET /guilds/{guild.id}/audit-logs.
func RouteGuildAuditLog(guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/audit-logs", guildID))
}

// RouteAutoModRules returns the route for {method} /guilds/{guild.id}/auto-moderation/rules.
func RouteAutoModRules(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/auto-moderation/rules", guildID))
}

// RouteAutoModRule returns the route for {method} /guilds/{guild.id}/auto-moderation/rules/{rule.id}.
func RouteAutoModRule(method string, guildID, ruleID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/auto-moderation/rules/%s", guildID, ruleID))
}

// RouteScheduledEvents returns the route for {method} /guilds/{guild.id}/scheduled-events.
func RouteScheduledEvents(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/scheduled-events", guildID))
}

// RouteScheduledEvent returns the route for {method} /guilds/{guild.id}/scheduled-events/{event.id}.
func RouteScheduledEvent(method string, guildID, eventID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/scheduled-events/%s", guildID, eventID))
}

// RouteScheduledEventUsers returns the route for GET /guilds/{guild.id}/scheduled-events/{event.id}/users.
func RouteScheduledEventUsers(guildID, eventID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/guilds/%s/scheduled-events/%s/users", guildID, eventID))
}

// RouteStageInstances returns the route for POST /stage-instances.
func RouteStageInstances() Route {
	return ParseRoute(http.MethodPost, "/stage-instances")
}

// RouteStageInstance returns the route for {method} /stage-instances/{channel.id}.
func RouteStageInstance(method string, channelID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/stage-instances/%s", channelID))
}

// RouteGuildEmojis returns the route for {method} /guilds/{guild.id}/emojis.
func RouteGuildEmojis(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/emojis", guildID))
}

// RouteGuildEmoji returns the route for {method} /guilds/{guild.id}/emojis/{emoji.id}.
func RouteGuildEmoji(method string, guildID, emojiID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/emojis/%s", guildID, emojiID))
}

// RouteApplicationEmojis returns the route for {method} /applications/{application.id}/emojis.
func RouteApplicationEmojis(method string, appID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/emojis", appID))
}

// RouteApplicationEmoji returns the route for {method} /applications/{application.id}/emojis/{emoji.id}.
func RouteApplicationEmoji(method string, appID, emojiID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/emojis/%s", appID, emojiID))
}

// RouteSticker returns the route for GET /stickers/{sticker.id}.
func RouteSticker(stickerID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/stickers/%s", stickerID))
}

// RouteStickerPacks returns the route for GET /sticker-packs.
func RouteStickerPacks() Route {
	return ParseRoute(http.MethodGet, "/sticker-packs")
}

// RouteGuildStickers returns the route for {method} /guilds/{guild.id}/stickers.
func RouteGuildStickers(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/stickers", guildID))
}

// RouteGuildSticker returns the route for {method} /guilds/{guild.id}/stickers/{sticker.id}.
func RouteGuildSticker(method string, guildID, stickerID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/stickers/%s", guildID, stickerID))
}

// RouteSendSoundboardSound returns the route for POST /channels/{channel.id}/send-soundboard-sound.
func RouteSendSoundboardSound(channelID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/channels/%s/send-soundboard-sound", channelID))
}

// RouteDefaultSoundboardSounds returns the route for GET /soundboard-default-sounds.
func RouteDefaultSoundboardSounds() Route {
	return ParseRoute(http.MethodGet, "/soundboard-default-sounds")
}

// RouteGuildSoundboardSounds returns the route for {method} /guilds/{guild.id}/soundboard-sounds.
func RouteGuildSoundboardSounds(method string, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/soundboard-sounds", guildID))
}

// RouteGuildSoundboardSound returns the route for {method} /guilds/{guild.id}/soundboard-sounds/{sound.id}.
func RouteGuildSoundboardSound(method string, guildID, soundID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/guilds/%s/soundboard-sounds/%s", guildID, soundID))
}

// RouteGlobalApplicationCommands returns the route for {method} /applications/{application.id}/commands.
func RouteGlobalApplicationCommands(method string, appID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/commands", appID))
}

// RouteGlobalApplicationCommand returns the route for {method} /applications/{application.id}/commands/{command.id}.
func RouteGlobalApplicationCommand(method string, appID, cmdID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/commands/%s", appID, cmdID))
}

// RouteGuildApplicationCommands returns the route for {method} /applications/{application.id}/guilds/{guild.id}/commands.
func RouteGuildApplicationCommands(method string, appID, guildID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/guilds/%s/commands", appID, guildID))
}

// RouteGuildApplicationCommand returns the route for {method} /applications/{application.id}/guilds/{guild.id}/commands/{command.id}.
func RouteGuildApplicationCommand(method string, appID, guildID, cmdID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/guilds/%s/commands/%s", appID, guildID, cmdID))
}

// RouteGuildCommandPermissionsList returns the route for GET /applications/{application.id}/guilds/{guild.id}/commands/permissions.
func RouteGuildCommandPermissionsList(appID, guildID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/applications/%s/guilds/%s/commands/permissions", appID, guildID))
}

// RouteGuildCommandPermissions returns the route for {method} /applications/{application.id}/guilds/{guild.id}/commands/{command.id}/permissions.
func RouteGuildCommandPermissions(method string, appID, guildID, cmdID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/guilds/%s/commands/%s/permissions", appID, guildID, cmdID))
}

// RouteInteractionCallback returns the route for POST /interactions/{interaction.id}/{interaction.token}/callback.
func RouteInteractionCallback(interactionID snowflake.ID, token string) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/interactions/%s/%s/callback", interactionID, escapePathSegment(token)))
}

// RouteCurrentApplication returns the route for {method} /applications/@me.
func RouteCurrentApplication(method string) Route {
	return ParseRoute(method, "/applications/@me")
}

// RouteApplicationRoleConnectionMetadata returns the route for {method} /applications/{application.id}/role-connections/metadata.
func RouteApplicationRoleConnectionMetadata(method string, appID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/role-connections/metadata", appID))
}

// RouteSKUs returns the route for GET /applications/{application.id}/skus.
func RouteSKUs(appID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/applications/%s/skus", appID))
}

// RouteEntitlements returns the route for {method} /applications/{application.id}/entitlements.
func RouteEntitlements(method string, appID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/entitlements", appID))
}

// RouteEntitlement returns the route for {method} /applications/{application.id}/entitlements/{entitlement.id}.
func RouteEntitlement(method string, appID, entitlementID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/applications/%s/entitlements/%s", appID, entitlementID))
}

// RouteEntitlementConsume returns the route for POST /applications/{application.id}/entitlements/{entitlement.id}/consume.
func RouteEntitlementConsume(appID, entitlementID snowflake.ID) Route {
	return ParseRoute(http.MethodPost, fmt.Sprintf("/applications/%s/entitlements/%s/consume", appID, entitlementID))
}

// RouteSKUSubscriptions returns the route for GET /skus/{sku.id}/subscriptions.
func RouteSKUSubscriptions(skuID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/skus/%s/subscriptions", skuID))
}

// RouteSKUSubscription returns the route for GET /skus/{sku.id}/subscriptions/{subscription.id}.
func RouteSKUSubscription(skuID, subscriptionID snowflake.ID) Route {
	return ParseRoute(http.MethodGet, fmt.Sprintf("/skus/%s/subscriptions/%s", skuID, subscriptionID))
}

// RouteOAuth2Token returns the route for POST /oauth2/token.
func RouteOAuth2Token() Route {
	return ParseRoute(http.MethodPost, "/oauth2/token")
}

// RouteOAuth2TokenRevoke returns the route for POST /oauth2/token/revoke.
func RouteOAuth2TokenRevoke() Route {
	return ParseRoute(http.MethodPost, "/oauth2/token/revoke")
}

// RouteOAuth2CurrentAuthorization returns the route for GET /oauth2/@me.
func RouteOAuth2CurrentAuthorization() Route {
	return ParseRoute(http.MethodGet, "/oauth2/@me")
}

// RouteCurrentUserConnections returns the route for GET /users/@me/connections.
func RouteCurrentUserConnections() Route {
	return ParseRoute(http.MethodGet, "/users/@me/connections")
}

// RouteCurrentUserApplicationRoleConnection returns the route for {method} /users/@me/applications/{application.id}/role-connection.
func RouteCurrentUserApplicationRoleConnection(method string, appID snowflake.ID) Route {
	return ParseRoute(method, fmt.Sprintf("/users/@me/applications/%s/role-connection", appID))
}
