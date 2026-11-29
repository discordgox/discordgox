package types

import (
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// SKUType identifies a monetized product tier (durable, consumable, or subscription).
type SKUType uint8

const (
	// SKUTypeDurable is a one-time permanent purchase.
	SKUTypeDurable SKUType = 2
	// SKUTypeConsumable is a one-time purchase that can be consumed and bought again.
	SKUTypeConsumable SKUType = 3
	// SKUTypeSubscription is a recurring subscription SKU.
	SKUTypeSubscription SKUType = 5
	// SKUTypeSubscriptionGroup is a system-generated group of subscription SKUs.
	SKUTypeSubscriptionGroup SKUType = 6
)

// SKUFlags represents feature/availability flags on a Discord SKU.
type SKUFlags uint64

const (
	// SKUFlagAvailable indicates the SKU is available for purchase.
	SKUFlagAvailable SKUFlags = 1 << 2
	// SKUFlagGuildSubscription indicates a recurring subscription applied to a guild.
	SKUFlagGuildSubscription SKUFlags = 1 << 7
	// SKUFlagUserSubscription indicates a recurring subscription applied to a user.
	SKUFlagUserSubscription SKUFlags = 1 << 8
)

// SKUData represents a premium offering (SKU) owned by a Discord Application.
type SKUData struct {
	ID            snowflake.ID `json:"id"`
	Type          SKUType      `json:"type"`
	ApplicationID snowflake.ID `json:"application_id"`
	Name          string       `json:"name"`
	Slug          string       `json:"slug"`
	Flags         SKUFlags     `json:"flags"`
}

// EntitlementType identifies how a user or guild gained access to an EntitlementData.
type EntitlementType uint8

const (
	// EntitlementTypePurchase indicates an entitlement purchased by a user.
	EntitlementTypePurchase EntitlementType = 1
	// EntitlementTypePremiumSubscription indicates an entitlement granted by a Nitro subscription.
	EntitlementTypePremiumSubscription EntitlementType = 2
	// EntitlementTypeDeveloperGift indicates an entitlement gifted by the application developer.
	EntitlementTypeDeveloperGift EntitlementType = 3
	// EntitlementTypeTestModePurchase indicates a simulated entitlement created in test mode.
	EntitlementTypeTestModePurchase EntitlementType = 4
	// EntitlementTypeFreePurchase indicates an entitlement claimed at zero cost.
	EntitlementTypeFreePurchase EntitlementType = 5
	// EntitlementTypeUserGift indicates an entitlement gifted by another user.
	EntitlementTypeUserGift EntitlementType = 6
	// EntitlementTypePremiumPurchase indicates an entitlement bought with a Nitro discount.
	EntitlementTypePremiumPurchase EntitlementType = 7
	// EntitlementTypeApplicationSubscription indicates an active recurring application subscription.
	EntitlementTypeApplicationSubscription EntitlementType = 8
)

// EntitlementData represents a granted right to a premium SKU for a user or guild.
type EntitlementData struct {
	ID             snowflake.ID                  `json:"id"`
	SKUID          snowflake.ID                  `json:"sku_id"`
	ApplicationID  snowflake.ID                  `json:"application_id"`
	UserID         option.Optional[snowflake.ID] `json:"user_id,omitzero"`
	Type           EntitlementType               `json:"type"`
	Deleted        bool                          `json:"deleted"`
	StartsAt       option.Nullable[time.Time]    `json:"starts_at,omitzero"`
	EndsAt         option.Nullable[time.Time]    `json:"ends_at,omitzero"`
	GuildID        option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	Consumed       option.Optional[bool]         `json:"consumed,omitzero"`
	SubscriptionID option.Optional[snowflake.ID] `json:"subscription_id,omitzero"`
}

// SubscriptionStatus indicates the billing status of a Discord SubscriptionData.
type SubscriptionStatus uint8

const (
	// SubscriptionStatusActive indicates an active recurring subscription.
	SubscriptionStatusActive SubscriptionStatus = 0
	// SubscriptionStatusInactive indicates an expired or canceled subscription no longer granting access.
	SubscriptionStatusInactive SubscriptionStatus = 1
	// SubscriptionStatusEnding indicates a canceled subscription active until the end of the current period.
	SubscriptionStatusEnding SubscriptionStatus = 2
)

// SubscriptionData represents a recurring subscription to one or more SKUs.
type SubscriptionData struct {
	ID                 snowflake.ID               `json:"id"`
	UserID             snowflake.ID               `json:"user_id"`
	SKUIDs             []snowflake.ID             `json:"sku_ids"`
	EntitlementIDs     []snowflake.ID             `json:"entitlement_ids"`
	RenewalSKUIDs      []snowflake.ID             `json:"renewal_sku_ids,omitzero"`
	CurrentPeriodStart time.Time                  `json:"current_period_start"`
	CurrentPeriodEnd   time.Time                  `json:"current_period_end"`
	Status             SubscriptionStatus         `json:"status"`
	CanceledAt         option.Nullable[time.Time] `json:"canceled_at,omitzero"`
	Country            option.Optional[string]    `json:"country,omitzero"`
}

// ApplicationRoleConnectionMetadataType selects comparison semantics for Linked Roles.
type ApplicationRoleConnectionMetadataType uint8

const (
	// RoleConnectionMetadataIntegerLessThanOrEqual checks whether the metadata integer is <= the threshold.
	RoleConnectionMetadataIntegerLessThanOrEqual ApplicationRoleConnectionMetadataType = 1
	// RoleConnectionMetadataIntegerGreaterThanOrEqual checks whether the metadata integer is >= the threshold.
	RoleConnectionMetadataIntegerGreaterThanOrEqual ApplicationRoleConnectionMetadataType = 2
	// RoleConnectionMetadataIntegerEqual checks whether the metadata integer equals the target.
	RoleConnectionMetadataIntegerEqual ApplicationRoleConnectionMetadataType = 3
	// RoleConnectionMetadataIntegerNotEqual checks whether the metadata integer differs from the target.
	RoleConnectionMetadataIntegerNotEqual ApplicationRoleConnectionMetadataType = 4
	// RoleConnectionMetadataDatetimeLessThanOrEqual checks whether the metadata timestamp is <= the threshold.
	RoleConnectionMetadataDatetimeLessThanOrEqual ApplicationRoleConnectionMetadataType = 5
	// RoleConnectionMetadataDatetimeGreaterThanOrEqual checks whether the metadata timestamp is >= the threshold.
	RoleConnectionMetadataDatetimeGreaterThanOrEqual ApplicationRoleConnectionMetadataType = 6
	// RoleConnectionMetadataBooleanEqual checks whether the metadata boolean equals the target.
	RoleConnectionMetadataBooleanEqual ApplicationRoleConnectionMetadataType = 7
	// RoleConnectionMetadataBooleanNotEqual checks whether the metadata boolean differs from the target.
	RoleConnectionMetadataBooleanNotEqual ApplicationRoleConnectionMetadataType = 8
)

// ApplicationRoleConnectionMetadataData configures Linked Role verification attributes.
type ApplicationRoleConnectionMetadataData struct {
	Type                     ApplicationRoleConnectionMetadataType `json:"type"`
	Key                      string                                `json:"key"`
	Name                     string                                `json:"name"`
	NameLocalizations        map[Locale]string                     `json:"name_localizations,omitzero"`
	Description              string                                `json:"description"`
	DescriptionLocalizations map[Locale]string                     `json:"description_localizations,omitzero"`
}

// InstallParamsData specifies OAuth2 scopes and permissions for in-app authorization links.
type InstallParamsData struct {
	Scopes      []string `json:"scopes"`
	Permissions string   `json:"permissions"`
}

// TeamMemberData represents a developer belonging to an Application Team.
type TeamMemberData struct {
	MembershipState int          `json:"membership_state"`
	TeamID          snowflake.ID `json:"team_id"`
	User            UserData     `json:"user"`
	Role            string       `json:"role"`
}

// TeamData represents a Discord Developer Portal Team.
type TeamData struct {
	Icon        option.Nullable[string] `json:"icon,omitzero"`
	ID          snowflake.ID            `json:"id"`
	Members     []TeamMemberData        `json:"members"`
	Name        string                  `json:"name"`
	OwnerUserID snowflake.ID            `json:"owner_user_id"`
}

// IntegrationTypeConfiguration holds per-install-type OAuth2 defaults on an Application.
type IntegrationTypeConfiguration struct {
	OAuth2InstallParams *InstallParamsData `json:"oauth2_install_params,omitzero"`
}

// ApplicationData represents a Discord Application (GET/PATCH /applications/@me).
type ApplicationData struct {
	ID                             snowflake.ID                                                `json:"id"`
	Name                           string                                                      `json:"name"`
	Icon                           option.Nullable[string]                                     `json:"icon,omitzero"`
	Description                    string                                                      `json:"description"`
	RPCOrigins                     []string                                                    `json:"rpc_origins,omitzero"`
	BotPublic                      bool                                                        `json:"bot_public"`
	BotRequireCodeGrant            bool                                                        `json:"bot_require_code_grant"`
	Bot                            *UserData                                                   `json:"bot,omitzero"`
	TermsOfServiceURL              option.Optional[string]                                     `json:"terms_of_service_url,omitzero"`
	PrivacyPolicyURL               option.Optional[string]                                     `json:"privacy_policy_url,omitzero"`
	Owner                          *UserData                                                   `json:"owner,omitzero"`
	VerifyKey                      string                                                      `json:"verify_key"`
	Team                           *TeamData                                                   `json:"team,omitzero"`
	GuildID                        option.Optional[snowflake.ID]                               `json:"guild_id,omitzero"`
	Guild                          *GuildData                                                  `json:"guild,omitzero"`
	PrimarySKUID                   option.Optional[snowflake.ID]                               `json:"primary_sku_id,omitzero"`
	Slug                           option.Optional[string]                                     `json:"slug,omitzero"`
	CoverImage                     option.Optional[string]                                     `json:"cover_image,omitzero"`
	Flags                          option.Optional[int]                                        `json:"flags,omitzero"`
	ApproximateGuildCount          option.Optional[int]                                        `json:"approximate_guild_count,omitzero"`
	ApproximateUserInstallCount    option.Optional[int]                                        `json:"approximate_user_install_count,omitzero"`
	RedirectURIs                   []string                                                    `json:"redirect_uris,omitzero"`
	InteractionsEndpointURL        option.Nullable[string]                                     `json:"interactions_endpoint_url,omitzero"`
	RoleConnectionsVerificationURL option.Nullable[string]                                     `json:"role_connections_verification_url,omitzero"`
	Tags                           []string                                                    `json:"tags,omitzero"`
	InstallParams                  *InstallParamsData                                          `json:"install_params,omitzero"`
	IntegrationTypesConfig         map[ApplicationIntegrationType]IntegrationTypeConfiguration `json:"integration_types_config,omitzero"`
	CustomInstallURL               option.Optional[string]                                     `json:"custom_install_url,omitzero"`
}

// ApplicationCommandPermissionType identifies the target entity of a command permission override.
type ApplicationCommandPermissionType uint8

const (
	// CommandPermissionRole targets a guild role.
	CommandPermissionRole ApplicationCommandPermissionType = 1
	// CommandPermissionUser targets a guild member or user.
	CommandPermissionUser ApplicationCommandPermissionType = 2
	// CommandPermissionChannel targets a guild channel.
	CommandPermissionChannel ApplicationCommandPermissionType = 3
)

// ApplicationCommandPermissionData enables or disables a command for a role, user, or channel.
type ApplicationCommandPermissionData struct {
	ID         snowflake.ID                     `json:"id"`
	Type       ApplicationCommandPermissionType `json:"type"`
	Permission bool                             `json:"permission"`
}

// GuildApplicationCommandPermissionsData wraps command permission overrides for a guild command.
type GuildApplicationCommandPermissionsData struct {
	ID            snowflake.ID                       `json:"id"`
	ApplicationID snowflake.ID                       `json:"application_id"`
	GuildID       snowflake.ID                       `json:"guild_id"`
	Permissions   []ApplicationCommandPermissionData `json:"permissions"`
}
