package discord_test

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

func ExampleEmbedBuilder() {
	embed := builders.NewEmbed().
		SetTitle("System Report").
		SetDescription("All shards healthy").
		SetColor(0x000000). // Pure black preserved cleanly with option.Optional[int]
		AddField("Shards", "4", true)

	data, err := embed.Build()
	if err != nil {
		panic(err)
	}
	fmt.Println(data.Title, data.Color.ValueOr(-1), len(data.Fields))
	// Output:
	// System Report 0 1
}

func ExampleSlashCommandBuilder() {
	cmd := builders.NewSlashCommand("config", "Server configuration").
		AddSubcommandGroup(
			builders.NewSubcommandGroup("roles", "Role rules").
				AddSubcommand(
					builders.NewSubcommand("add", "Add a role").
						AddOptions(builders.RoleOption("role", "Target role").SetRequired(true)),
				),
		)

	data, err := cmd.Build()
	if err != nil {
		panic(err)
	}
	fmt.Println(data.Name, data.Options[0].Name, data.Options[0].Options[0].Name)
	// Output:
	// config roles add
}

func ExampleRouter() {
	client, err := discord.New("")
	if err != nil {
		panic(err)
	}

	r := client.Router()
	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		fmt.Println("closing ticket:", c.Params.Value("id"))
		return nil
	})

	matched, err := r.Dispatch(context.Background(), &discord.Interaction{
		Client: client,
		Data: types.InteractionData{
			Type: types.InteractionTypeMessageComponent,
			Data: &types.InteractionPayloadData{
				CustomID:      "ticket:close:4242",
				ComponentType: option.Some(types.ComponentTypeButton),
			},
		},
	})
	fmt.Println(matched, err)
	// Output:
	// closing ticket: 4242
	// true <nil>
}

func ExampleRoleBuilder() {
	params, err := builders.NewRole().
		SetName("Moderator").
		SetColor(0x000000). // Pure black preserved explicitly in JSON
		SetPermissions(0).  // Clears role permissions explicitly
		SetHoist(false).
		Build()
	if err != nil {
		panic(err)
	}
	raw, err := jsonv2.Marshal(params)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(raw))
	// Output:
	// {"name":"Moderator","permissions":"0","color":0,"hoist":false}
}

func ExampleAutoModRuleBuilder() {
	params, err := builders.NewAutoModRule("Block Invites", types.AutoModEventMessageSend, types.AutoModTriggerKeyword).
		AddKeywords("discord.gg/*").
		AddBlockMessageAction("Invite links are not allowed.").
		SetEnabled(false).
		BuildCreate()
	if err != nil {
		panic(err)
	}
	fmt.Println(params.Name, params.TriggerType, len(params.Actions), params.Enabled.ValueOr(true))
	// Output:
	// Block Invites 1 1 false
}

func ExamplePresenceBuilder() {
	presence := builders.NewPresence().
		SetStatus(types.PresenceStatusOnline).
		AddActivities(builders.NewPlayingActivity("discord.go v1.0.0")).
		Build()

	fmt.Println(presence.Status, len(presence.Activities), presence.Activities[0].Name)
	// Output:
	// online 1 discord.go v1.0.0
}

func ExampleAPIError() {
	raw := []byte(`{"code":50013,"message":"Missing Permissions","errors":{"components":{"0":{"custom_id":{"_errors":[{"code":"BASE_TYPE_REQUIRED","message":"This field is required"}]}}}}}`)
	var apiErr types.APIError
	if err := jsonv2.Unmarshal(raw, &apiErr); err != nil {
		panic(err)
	}
	var err error = &apiErr
	fmt.Println(errors.Is(err, types.ErrCodeMissingPermissions), apiErr.FlattenErrors()[0])
	// Output:
	// true components[0].custom_id[BASE_TYPE_REQUIRED]: This field is required
}

func ExampleWithSafeClones() {
	ctx := context.Background()
	st := cache.NewStateCache(cache.WithSafeClones(cache.DefaultConfig()))

	_ = st.Guilds.Set(ctx, snowflake.ID(100), types.GuildData{
		ID:       100,
		Name:     "Core Guild",
		Features: []string{"COMMUNITY"},
	})

	g1, _, _ := st.Guilds.Get(ctx, snowflake.ID(100))
	g1.Features[0] = "MUTATED"

	g2, _, _ := st.Guilds.Get(ctx, snowflake.ID(100))
	fmt.Println(g2.Features[0])
	// Output:
	// COMMUNITY
}
