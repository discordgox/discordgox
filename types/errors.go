package types

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ErrorCode represents a typed Discord REST API JSON error code.
// It implements the error interface so callers can use errors.Is(err, types.ErrCodeMissingPermissions).
type ErrorCode int

// Error implements error for ErrorCode.
func (c ErrorCode) Error() string {
	return fmt.Sprintf("discord API error code %d", int(c))
}

// Discord JSON API error codes (adapted from bwmarrin/discordgo BSD-3-Clause and disgoorg/disgo Apache-2.0).
const (
	ErrCodeGeneralError ErrorCode = 0

	// Unknown resources (10001..10199)
	ErrCodeUnknownAccount                        ErrorCode = 10001
	ErrCodeUnknownApplication                    ErrorCode = 10002
	ErrCodeUnknownChannel                        ErrorCode = 10003
	ErrCodeUnknownGuild                          ErrorCode = 10004
	ErrCodeUnknownIntegration                    ErrorCode = 10005
	ErrCodeUnknownInvite                         ErrorCode = 10006
	ErrCodeUnknownMember                         ErrorCode = 10007
	ErrCodeUnknownMessage                        ErrorCode = 10008
	ErrCodeUnknownOverwrite                      ErrorCode = 10009
	ErrCodeUnknownProvider                       ErrorCode = 10010
	ErrCodeUnknownRole                           ErrorCode = 10011
	ErrCodeUnknownToken                          ErrorCode = 10012
	ErrCodeUnknownUser                           ErrorCode = 10013
	ErrCodeUnknownEmoji                          ErrorCode = 10014
	ErrCodeUnknownWebhook                        ErrorCode = 10015
	ErrCodeUnknownWebhookService                 ErrorCode = 10016
	ErrCodeUnknownSession                        ErrorCode = 10020
	ErrCodeUnknownAsset                          ErrorCode = 10021
	ErrCodeUnknownBan                            ErrorCode = 10026
	ErrCodeUnknownSKU                            ErrorCode = 10027
	ErrCodeUnknownStoreListing                   ErrorCode = 10028
	ErrCodeUnknownEntitlement                    ErrorCode = 10029
	ErrCodeUnknownBuild                          ErrorCode = 10030
	ErrCodeUnknownLobby                          ErrorCode = 10031
	ErrCodeUnknownBranch                         ErrorCode = 10032
	ErrCodeUnknownStoreDirectoryLayout           ErrorCode = 10033
	ErrCodeUnknownRedistributable                ErrorCode = 10036
	ErrCodeUnknownGiftCode                       ErrorCode = 10038
	ErrCodeUnknownStream                         ErrorCode = 10049
	ErrCodeUnknownPremiumServerSubscribeCooldown ErrorCode = 10050
	ErrCodeUnknownGuildTemplate                  ErrorCode = 10057
	ErrCodeUnknownDiscoverableServerCategory     ErrorCode = 10059
	ErrCodeUnknownSticker                        ErrorCode = 10060
	ErrCodeUnknownStickerPack                    ErrorCode = 10061
	ErrCodeUnknownInteraction                    ErrorCode = 10062
	ErrCodeUnknownApplicationCommand             ErrorCode = 10063
	ErrCodeUnknownVoiceState                     ErrorCode = 10065
	ErrCodeUnknownApplicationCommandPermissions  ErrorCode = 10066
	ErrCodeUnknownStageInstance                  ErrorCode = 10067
	ErrCodeUnknownGuildMemberVerificationForm    ErrorCode = 10068
	ErrCodeUnknownGuildWelcomeScreen             ErrorCode = 10069
	ErrCodeUnknownGuildScheduledEvent            ErrorCode = 10070
	ErrCodeUnknownGuildScheduledEventUser        ErrorCode = 10071
	ErrCodeUnknownTag                            ErrorCode = 10087
	ErrCodeUnknownSound                          ErrorCode = 10097
	ErrCodeUnknownInviteTargetUsersJob           ErrorCode = 10124
	ErrCodeUnknownInviteTargetUsers              ErrorCode = 10129

	// Authorization / action errors (20001..20099)
	ErrCodeBotsCannotUseEndpoint               ErrorCode = 20001
	ErrCodeOnlyBotsCanUseEndpoint              ErrorCode = 20002
	ErrCodeExplicitContentCannotBeSent         ErrorCode = 20009
	ErrCodeNotAuthorizedToPerformThisAction    ErrorCode = 20012
	ErrCodeActionRequiresPremiumSubscription   ErrorCode = 20015
	ErrCodeSlowmodeRateLimit                   ErrorCode = 20016
	ErrCodeOnlyOwnerCanPerformThisAction       ErrorCode = 20018
	ErrCodeAnnouncementEditLimitReached        ErrorCode = 20022
	ErrCodeUnderMinimumAge                     ErrorCode = 20024
	ErrCodeChannelWriteRateLimit               ErrorCode = 20028
	ErrCodeServerWriteRateLimit                ErrorCode = 20029
	ErrCodeStageTopicOrNameBlocked             ErrorCode = 20031
	ErrCodeGuildPremiumSubscriptionLevelTooLow ErrorCode = 20035

	// Maximum limits (30001..30099)
	ErrCodeMaximumGuildsReached                          ErrorCode = 30001
	ErrCodeMaximumFriendsReached                         ErrorCode = 30002
	ErrCodeMaximumPinsReached                            ErrorCode = 30003
	ErrCodeMaximumRecipientsReached                      ErrorCode = 30004
	ErrCodeMaximumGuildRolesReached                      ErrorCode = 30005
	ErrCodeMaximumWebhooksReached                        ErrorCode = 30007
	ErrCodeMaximumEmojisReached                          ErrorCode = 30008
	ErrCodeTooManyReactions                              ErrorCode = 30010
	ErrCodeMaximumGroupDMsReached                        ErrorCode = 30011
	ErrCodeMaximumGuildChannelsReached                   ErrorCode = 30013
	ErrCodeMaximumAttachmentsReached                     ErrorCode = 30015
	ErrCodeMaximumInvitesReached                         ErrorCode = 30016
	ErrCodeMaximumAnimatedEmojisReached                  ErrorCode = 30018
	ErrCodeMaximumServerMembersReached                   ErrorCode = 30019
	ErrCodeMaximumServerCategoriesReached                ErrorCode = 30030
	ErrCodeGuildAlreadyHasTemplate                       ErrorCode = 30031
	ErrCodeMaximumApplicationCommandsReached             ErrorCode = 30032
	ErrCodeMaximumThreadParticipantsReached              ErrorCode = 30033
	ErrCodeMaximumDailyApplicationCommandCreatesReached  ErrorCode = 30034
	ErrCodeMaximumBansForNonGuildMembersExceeded         ErrorCode = 30035
	ErrCodeMaximumBansFetchesReached                     ErrorCode = 30037
	ErrCodeMaximumUncompletedGuildScheduledEventsReached ErrorCode = 30038
	ErrCodeMaximumStickersReached                        ErrorCode = 30039
	ErrCodeMaximumPruneRequestsReached                   ErrorCode = 30040
	ErrCodeMaximumGuildWidgetSettingsUpdatesReached      ErrorCode = 30042
	ErrCodeMaximumSoundboardSoundsReached                ErrorCode = 30045
	ErrCodeMaximumEditsToOldMessagesReached              ErrorCode = 30046
	ErrCodeMaximumPinnedThreadsInForumChannelReached     ErrorCode = 30047
	ErrCodeMaximumTagsInForumChannelReached              ErrorCode = 30048
	ErrCodeBitrateTooHighForChannelType                  ErrorCode = 30052
	ErrCodeMaximumPremiumEmojisReached                   ErrorCode = 30056
	ErrCodeMaximumWebhooksPerGuildReached                ErrorCode = 30058
	ErrCodeMaximumChannelPermissionOverwritesReached     ErrorCode = 30060
	ErrCodeChannelsForGuildTooLarge                      ErrorCode = 30061
	ErrCodeMaximumInviteTargetUsersReached               ErrorCode = 30084

	// Temporary / rate limit / precondition errors (40001..40999)
	ErrCodeUnauthorized                          ErrorCode = 40001
	ErrCodeAccountVerificationRequired           ErrorCode = 40002
	ErrCodeOpeningDirectMessagesTooFast          ErrorCode = 40003
	ErrCodeSendMessagesTemporarilyDisabled       ErrorCode = 40004
	ErrCodeRequestEntityTooLarge                 ErrorCode = 40005
	ErrCodeFeatureTemporarilyDisabled            ErrorCode = 40006
	ErrCodeUserBannedFromGuild                   ErrorCode = 40007
	ErrCodeOnlyOneChannelParentModifiedAtATime   ErrorCode = 40009
	ErrCodeConnectionRevoked                     ErrorCode = 40012
	ErrCodeOnlyConsumableSKUsCanBeConsumed       ErrorCode = 40018
	ErrCodeCanOnlyDeleteSandboxEntitlements      ErrorCode = 40019
	ErrCodeTargetUserNotConnectedToVoice         ErrorCode = 40032
	ErrCodeMessageAlreadyCrossposted             ErrorCode = 40033
	ErrCodeApplicationCommandNameAlreadyExists   ErrorCode = 40041
	ErrCodeApplicationInteractionFailedToSend    ErrorCode = 40043
	ErrCodeCannotSendMessageInForumChannel       ErrorCode = 40058
	ErrCodeInteractionAlreadyAcknowledged        ErrorCode = 40060
	ErrCodeTagNamesMustBeUnique                  ErrorCode = 40061
	ErrCodeServiceResourceRateLimited            ErrorCode = 40062
	ErrCodeNoTagsAvailableForNonModerators       ErrorCode = 40066
	ErrCodeTagRequiredToCreateForumPost          ErrorCode = 40067
	ErrCodeEntitlementAlreadyGranted             ErrorCode = 40074
	ErrCodeInteractionMaxFollowUpMessagesReached ErrorCode = 40094
	ErrCodeInviteTargetUsersAlreadyProcessing    ErrorCode = 40114
	ErrCodeInviteTargetUsersFileNotProcessed     ErrorCode = 40115
	ErrCodeCloudflareBlockingRequest             ErrorCode = 40333

	// Invalid / missing errors (50001..50999)
	ErrCodeMissingAccess                                ErrorCode = 50001
	ErrCodeInvalidAccountType                           ErrorCode = 50002
	ErrCodeCannotExecuteActionOnDMChannel               ErrorCode = 50003
	ErrCodeGuildWidgetDisabled                          ErrorCode = 50004
	ErrCodeCannotEditFromAnotherUser                    ErrorCode = 50005
	ErrCodeCannotSendEmptyMessage                       ErrorCode = 50006
	ErrCodeCannotSendMessagesToUser                     ErrorCode = 50007
	ErrCodeCannotSendMessagesInNonTextChannel           ErrorCode = 50008
	ErrCodeChannelVerificationLevelTooHigh              ErrorCode = 50009
	ErrCodeOAuth2ApplicationDoesNotHaveBot              ErrorCode = 50010
	ErrCodeOAuth2ApplicationLimitReached                ErrorCode = 50011
	ErrCodeInvalidOAuth2State                           ErrorCode = 50012
	ErrCodeMissingPermissions                           ErrorCode = 50013
	ErrCodeInvalidAuthenticationToken                   ErrorCode = 50014
	ErrCodeNoteTooLong                                  ErrorCode = 50015
	ErrCodeTooFewOrTooManyMessagesToDelete              ErrorCode = 50016
	ErrCodeInvalidMFALevel                              ErrorCode = 50017
	ErrCodeMessageCanOnlyBePinnedToOriginalChannel      ErrorCode = 50019
	ErrCodeInviteCodeInvalidOrTaken                     ErrorCode = 50020
	ErrCodeCannotExecuteActionOnSystemMessage           ErrorCode = 50021
	ErrCodeCannotExecuteActionOnChannelType             ErrorCode = 50024
	ErrCodeInvalidOAuth2AccessToken                     ErrorCode = 50025
	ErrCodeMissingRequiredOAuth2Scope                   ErrorCode = 50026
	ErrCodeInvalidWebhookToken                          ErrorCode = 50027
	ErrCodeInvalidRole                                  ErrorCode = 50028
	ErrCodeInvalidRecipients                            ErrorCode = 50033
	ErrCodeMessageTooOldForBulkDelete                   ErrorCode = 50034
	ErrCodeInvalidFormBody                              ErrorCode = 50035
	ErrCodeInviteAcceptedToGuildBotNotIn                ErrorCode = 50036
	ErrCodeInvalidActivityAction                        ErrorCode = 50039
	ErrCodeInvalidAPIVersion                            ErrorCode = 50041
	ErrCodeFileTooLarge                                 ErrorCode = 50045
	ErrCodeInvalidFileUploaded                          ErrorCode = 50046
	ErrCodeCannotSelfRedeemGift                         ErrorCode = 50054
	ErrCodeInvalidGuild                                 ErrorCode = 50055
	ErrCodeInvalidSKU                                   ErrorCode = 50057
	ErrCodeInvalidRequestOrigin                         ErrorCode = 50067
	ErrCodeInvalidMessageType                           ErrorCode = 50068
	ErrCodePaymentSourceRequiredToRedeemGift            ErrorCode = 50070
	ErrCodeCannotModifySystemWebhook                    ErrorCode = 50073
	ErrCodeCannotDeleteCommunityRequiredChannel         ErrorCode = 50074
	ErrCodeCannotEditStickersWithinMessage              ErrorCode = 50080
	ErrCodeInvalidStickerSent                           ErrorCode = 50081
	ErrCodeOperationOnArchivedThread                    ErrorCode = 50083
	ErrCodeInvalidThreadNotificationSettings            ErrorCode = 50084
	ErrCodeBeforeValueEarlierThanThreadCreation         ErrorCode = 50085
	ErrCodeCommunityServerChannelsMustBeText            ErrorCode = 50086
	ErrCodeEntityTypeDifferentFromEventEntity           ErrorCode = 50091
	ErrCodeServerNotAvailableInLocation                 ErrorCode = 50095
	ErrCodeServerNeedsMonetizationEnabled               ErrorCode = 50097
	ErrCodeServerNeedsMoreBoosts                        ErrorCode = 50101
	ErrCodeInvalidRequestBodyJSON                       ErrorCode = 50109
	ErrCodeProvidedFileInvalid                          ErrorCode = 50110
	ErrCodeProvidedFileTypeInvalid                      ErrorCode = 50123
	ErrCodeProvidedFileDurationExceedsMaximum           ErrorCode = 50124
	ErrCodeOwnerCannotBePendingMember                   ErrorCode = 50131
	ErrCodeOwnershipCannotBeTransferredToBot            ErrorCode = 50132
	ErrCodeFailedToResizeAssetBelowMaximumSize          ErrorCode = 50138
	ErrCodeCannotMixSubscriptionAndNonSubscriptionRoles ErrorCode = 50144
	ErrCodeCannotConvertBetweenPremiumAndNormalEmoji    ErrorCode = 50145
	ErrCodeUploadedFileNotFound                         ErrorCode = 50146
	ErrCodeSpecifiedEmojiInvalid                        ErrorCode = 50151
	ErrCodeVoiceMessagesDoNotSupportAdditionalContent   ErrorCode = 50159
	ErrCodeVoiceMessagesMustHaveSingleAudioAttachment   ErrorCode = 50160
	ErrCodeVoiceMessagesMustHaveSupportingMetadata      ErrorCode = 50161
	ErrCodeVoiceMessagesCannotBeEdited                  ErrorCode = 50162
	ErrCodeCannotDeleteGuildSubscriptionIntegration     ErrorCode = 50163
	ErrCodeCannotSendVoiceEffectWhenMutedOrSuppressed   ErrorCode = 50167
	ErrCodeCannotSendVoiceMessagesInChannel             ErrorCode = 50173
	ErrCodeUserAccountMustFirstBeVerified               ErrorCode = 50178
	ErrCodeProvidedFileDoesNotHaveValidDuration         ErrorCode = 50192
	ErrCodeInviteIsExpired                              ErrorCode = 50270
	ErrCodeCannotSendMessagesNoMutualGuilds             ErrorCode = 50278
	ErrCodeNoPermissionToSendSticker                    ErrorCode = 50600

	// 2FA, identity, reactions, search, stage, threads, stickers, automod, polls, provisional accounts
	ErrCodeTwoFactorRequired                                  ErrorCode = 60003
	ErrCodeNoUsersWithDiscordTagExist                         ErrorCode = 80004
	ErrCodeReactionBlocked                                    ErrorCode = 90001
	ErrCodeUserCannotUseBurstReactions                        ErrorCode = 90002
	ErrCodeIndexNotYetAvailable                               ErrorCode = 110000
	ErrCodeApplicationNotYetAvailable                         ErrorCode = 110001
	ErrCodeAPIResourceOverloaded                              ErrorCode = 130000
	ErrCodeStageAlreadyOpen                                   ErrorCode = 150006
	ErrCodeCannotReplyWithoutReadMessageHistoryPermission     ErrorCode = 160002
	ErrCodeThreadAlreadyCreatedForMessage                     ErrorCode = 160004
	ErrCodeThreadLocked                                       ErrorCode = 160005
	ErrCodeMaximumActiveThreadsReached                        ErrorCode = 160006
	ErrCodeMaximumActiveAnnouncementThreadsReached            ErrorCode = 160007
	ErrCodeCannotForwardWithoutReadMessageHistory             ErrorCode = 160009
	ErrCodeNSFWChannelMessageReferenceNotAllowed              ErrorCode = 160010
	ErrCodeCannotForwardMessageWithUnreadableContent          ErrorCode = 160014
	ErrCodeInvalidJSONForUploadedLottieFile                   ErrorCode = 170001
	ErrCodeUploadedLottiesCannotContainRasterizedImages       ErrorCode = 170002
	ErrCodeStickerMaximumFramerateExceeded                    ErrorCode = 170003
	ErrCodeStickerFrameCountExceedsMaximum                    ErrorCode = 170004
	ErrCodeLottieAnimationMaximumDimensionsExceeded           ErrorCode = 170005
	ErrCodeStickerFrameRateTooSmallOrTooLarge                 ErrorCode = 170006
	ErrCodeStickerAnimationDurationExceedsMaximum             ErrorCode = 170007
	ErrCodeCannotUpdateFinishedEvent                          ErrorCode = 180000
	ErrCodeFailedToCreateStageForStageEvent                   ErrorCode = 180002
	ErrCodeMessageBlockedByAutoMod                            ErrorCode = 200000
	ErrCodeTitleBlockedByAutoMod                              ErrorCode = 200001
	ErrCodeWebhooksPostedToForumMustHaveThreadNameOrID        ErrorCode = 220001
	ErrCodeWebhooksPostedToForumCannotHaveBothThreadNameAndID ErrorCode = 220002
	ErrCodeWebhooksCanOnlyCreateThreadsInForumChannels        ErrorCode = 220003
	ErrCodeWebhookServicesCannotBeUsedInForumChannels         ErrorCode = 220004
	ErrCodeMessageBlockedByHarmfulLinksFilter                 ErrorCode = 240000
	ErrCodeAccessToJoiningNewServersLimited                   ErrorCode = 340015
	ErrCodeCannotEnableOnboardingRequirementsNotMet           ErrorCode = 350000
	ErrCodeCannotUpdateOnboardingWhileBelowRequirements       ErrorCode = 350001
	ErrCodeAccessToFileUploadsLimitedForGuild                 ErrorCode = 400001
	ErrCodeFailedToBanUsers                                   ErrorCode = 500000
	ErrCodePollVotingBlocked                                  ErrorCode = 520000
	ErrCodePollExpired                                        ErrorCode = 520001
	ErrCodeInvalidChannelTypeForPollCreation                  ErrorCode = 520002
	ErrCodeCannotEditPollMessage                              ErrorCode = 520003
	ErrCodeCannotUseEmojiIncludedWithPoll                     ErrorCode = 520004
	ErrCodeCannotExpireNonPollMessage                         ErrorCode = 520006
	ErrCodeProvisionalAccountsPermissionNotGranted            ErrorCode = 530000
	ErrCodeIDTokenJWTExpired                                  ErrorCode = 530001
	ErrCodeIDTokenJWTIssuerMismatch                           ErrorCode = 530002
	ErrCodeIDTokenJWTAudienceMismatch                         ErrorCode = 530003
	ErrCodeIDTokenJWTIssuedTooLongAgo                         ErrorCode = 530004
	ErrCodeFailedToGenerateUniqueUsername                     ErrorCode = 530006
	ErrCodeInvalidClientSecret                                ErrorCode = 530007
)

// APIError represents an error JSON payload returned by Discord's REST API.
type APIError struct {
	HTTPStatus int            `json:"-"`
	Method     string         `json:"-"`
	URL        string         `json:"-"`
	Code       ErrorCode      `json:"code"`
	Message    string         `json:"message"`
	Errors     jsontext.Value `json:"errors,omitzero"`
}

// Is enables errors.Is matching against either a typed ErrorCode (e.g.
// errors.Is(err, types.ErrCodeMissingPermissions)) or a template *APIError
// matching Code and/or HTTPStatus.
func (e *APIError) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	switch t := target.(type) {
	case ErrorCode:
		return e.Code == t
	case *APIError:
		if t == nil {
			return false
		}
		if t.Code == 0 && t.HTTPStatus == 0 {
			return false
		}
		if t.Code != 0 && e.Code != t.Code {
			return false
		}
		if t.HTTPStatus != 0 && e.HTTPStatus != t.HTTPStatus {
			return false
		}
		return true
	default:
		return false
	}
}

// IsErrorCode reports whether err unwraps to an *APIError whose Code is among codes.
func IsErrorCode(err error, codes ...ErrorCode) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr == nil {
		return false
	}
	return slices.Contains(codes, apiErr.Code)
}

// Error implements the error interface with flattened field validation details.
func (e *APIError) Error() string {
	var b strings.Builder
	if e.HTTPStatus != 0 {
		fmt.Fprintf(&b, "discord API error %d (HTTP %d): %s", e.Code, e.HTTPStatus, e.Message)
	} else {
		fmt.Fprintf(&b, "discord API error %d: %s", e.Code, e.Message)
	}
	if flat := e.FlattenErrors(); len(flat) > 0 {
		b.WriteByte('\n')
		b.WriteString(strings.Join(flat, "\n"))
	}
	return b.String()
}

// FlattenErrors walks Discord's nested `_errors` tree and produces deterministic
// human-readable lines such as `components[0].custom_id[STRING_TYPE_MAX]: ...`.
func (e *APIError) FlattenErrors() []string {
	if len(e.Errors) == 0 {
		return nil
	}
	var root any
	if err := jsonv2.Unmarshal(e.Errors, &root); err != nil {
		return nil
	}
	var out []string
	flattenErrorNode(root, "", &out)
	return out
}

func flattenErrorNode(node any, path string, out *[]string) {
	switch v := node.(type) {
	case string:
		if v != "" {
			if path != "" {
				*out = append(*out, path+": "+v)
			} else {
				*out = append(*out, v)
			}
		}
	case []any:
		for _, item := range v {
			flattenErrorNode(item, path, out)
		}
	case map[string]any:
		// Leaf error object: {"code": "...", "message": "..."}
		if msg, ok := v["message"].(string); ok {
			code, _ := v["code"].(string)
			switch {
			case path != "" && code != "":
				*out = append(*out, fmt.Sprintf("%s[%s]: %s", path, code, msg))
			case code != "":
				*out = append(*out, fmt.Sprintf("%s: %s", code, msg))
			case path != "":
				*out = append(*out, fmt.Sprintf("%s: %s", path, msg))
			default:
				*out = append(*out, msg)
			}
			return
		}

		// Wrapper object: {"_errors": [...]}
		if errs, ok := v["_errors"]; ok {
			flattenErrorNode(errs, path, out)
		}

		keys := make([]string, 0, len(v))
		for k := range v {
			if k == "_errors" {
				continue
			}
			keys = append(keys, k)
		}
		slices.Sort(keys)

		for _, k := range keys {
			child := v[k]
			nextPath := joinErrorPath(path, k)
			flattenErrorNode(child, nextPath, out)
		}
	}
}

func joinErrorPath(parent, key string) string {
	if strings.HasPrefix(key, "_") {
		return parent
	}
	if parent == "" {
		return key
	}
	if _, err := strconv.Atoi(key); err == nil {
		return parent + "[" + key + "]"
	}
	return parent + "." + key
}
