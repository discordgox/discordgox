package types

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

func TestOAuth2TypesJSONV1V2Compat(t *testing.T) {
	t.Parallel()

	// OAuth2ScopeList marshals to space-delimited string under both v1 and v2.
	in := OAuth2TokenData{
		AccessToken:  "access-1",
		TokenType:    "Bearer",
		ExpiresIn:    604800,
		RefreshToken: option.Some("refresh-1"),
		Scope:        OAuth2ScopeList{ScopeIdentify, ScopeGuilds, ScopeGuildsJoin},
	}

	bV1, err := jsonv1.Marshal(in)
	if err != nil {
		t.Fatalf("v1 Marshal: %v", err)
	}
	if !strings.Contains(string(bV1), `"scope":"identify guilds guilds.join"`) {
		t.Fatalf("unexpected v1 JSON: %s", bV1)
	}

	bV2, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("v2 Marshal: %v", err)
	}
	if !strings.Contains(string(bV2), `"scope":"identify guilds guilds.join"`) {
		t.Fatalf("unexpected v2 JSON: %s", bV2)
	}

	var fromV1 OAuth2TokenData
	if err := jsonv2.Unmarshal(bV1, &fromV1); err != nil {
		t.Fatalf("v2 Unmarshal(v1): %v", err)
	}
	if !fromV1.Scope.HasAll(ScopeIdentify, ScopeGuilds, ScopeGuildsJoin) || fromV1.RefreshToken.ValueOr("") != "refresh-1" {
		t.Fatalf("decoded v1->v2 mismatch: %+v", fromV1)
	}

	var fromV2 OAuth2TokenData
	if err := jsonv1.Unmarshal(bV2, &fromV2); err != nil {
		t.Fatalf("v1 Unmarshal(v2): %v", err)
	}
	if fromV2.Scope.String() != "identify guilds guilds.join" {
		t.Fatalf("decoded v2->v1 mismatch: %+v", fromV2)
	}

	// Array and null decoding forms for OAuth2ScopeList.
	var arrScopes OAuth2ScopeList
	if err := jsonv2.Unmarshal([]byte(`["identify","email"]`), &arrScopes); err != nil {
		t.Fatalf("array unmarshal: %v", err)
	}
	if !arrScopes.HasAll(ScopeIdentify, ScopeEmail) || arrScopes.Has(ScopeGuilds) {
		t.Fatalf("array unmarshal result = %v", arrScopes)
	}
	if err := jsonv1.Unmarshal([]byte(`null`), &arrScopes); err != nil {
		t.Fatalf("null unmarshal: %v", err)
	}
	if arrScopes != nil || !arrScopes.IsZero() {
		t.Fatalf("expected nil/zero scopes on null, got %v", arrScopes)
	}

	// AuthorizationInfoData & ApplicationRoleConnectionData roundtrip.
	authInfo := AuthorizationInfoData{
		Application: ApplicationData{
			ID:   snowflake.ID(999),
			Name: "MyApp",
		},
		Scopes:  []OAuth2Scope{ScopeIdentify, ScopeRoleConnectionsWrite},
		Expires: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		User:    &UserData{ID: snowflake.ID(123), Username: "alice", Discriminator: "0"},
	}
	rawAuth, err := jsonv2.Marshal(authInfo)
	if err != nil {
		t.Fatal(err)
	}
	var gotAuth AuthorizationInfoData
	if err := jsonv1.Unmarshal(rawAuth, &gotAuth); err != nil {
		t.Fatal(err)
	}
	if gotAuth.Application.ID != 999 || gotAuth.User == nil || gotAuth.User.Username != "alice" || len(gotAuth.Scopes) != 2 {
		t.Fatalf("AuthorizationInfoData roundtrip mismatch: %+v", gotAuth)
	}

	roleConn := ApplicationRoleConnectionData{
		PlatformName:     option.Value("GameStats"),
		PlatformUsername: option.Null[string](),
		Metadata:         map[string]string{"wins": "42"},
	}
	rawRC, err := jsonv1.Marshal(roleConn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawRC), `"platform_username":null`) {
		t.Fatalf("expected null platform_username in %s", rawRC)
	}
	var gotRC ApplicationRoleConnectionData
	if err := jsonv2.Unmarshal(rawRC, &gotRC); err != nil {
		t.Fatal(err)
	}
	if gotRC.PlatformName.ValueOr("") != "GameStats" || !gotRC.PlatformUsername.IsNull() || gotRC.Metadata["wins"] != "42" {
		t.Fatalf("ApplicationRoleConnectionData roundtrip mismatch: %+v", gotRC)
	}
}
