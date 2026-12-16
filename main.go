package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"
	"github.com/disgoorg/snowflake/v2"
	"github.com/joho/godotenv"
)

var (
	discordToken string
	builditAPI   = "https://buildit.aosc.io/api"
	builditToken string
	guildID      snowflake.ID
	roleID       snowflake.ID
)

var commands = []discord.ApplicationCommandCreate{
	discord.SlashCommandCreate{
		Name:        "ping",
		Description: "Check alive",
	},
	discord.SlashCommandCreate{
		Name:        "build",
		Description: "Start a new pipeline",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        "branch",
				Description: "Git branch",
				Required:    true,
			},
			discord.ApplicationCommandOptionString{
				Name:        "packages",
				Description: "Packages separated by comma",
				Required:    true,
			},
			discord.ApplicationCommandOptionString{
				Name:        "archs",
				Description: "Architectures separated by comma",
				Required:    true,
			},
			discord.ApplicationCommandOptionBool{
				Name:        "with-topics",
				Description: "Opt in to the topic repository named after the branch",
			},
		},
	},
	discord.SlashCommandCreate{
		Name:        "pr",
		Description: "Start a new pipeline from a PR",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionInt{
				Name:        "pr",
				Description: "Pull request number",
				Required:    true,
			},
			discord.ApplicationCommandOptionString{
				Name:        "archs",
				Description: "Architectures separated by comma",
			},
		},
	},
}

type BuildReq struct {
	GitBranch string `json:"git_branch"`
	Packages  string `json:"packages"`
	Archs     string `json:"archs"`
	Options   string `json:"options,omitempty"`
}

type BuildPRReq struct {
	PR    int    `json:"pr"`
	Archs string `json:"archs,omitempty"`
}

type BuildRes struct {
	ID int `json:"id"`
}

func createPipeline(ctx context.Context, req BuildReq) (int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		builditAPI+"/pipeline/new",
		bytes.NewReader(body),
	)
	if err != nil {
		return 0, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+builditToken)
	httpReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("Buildit! returned %s : %s", resp.Status, msg)
	}

	var out BuildRes
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	return out.ID, nil
}

func createPRPipeline(ctx context.Context, req BuildPRReq) (int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		builditAPI+"/pipeline/new_pr",
		bytes.NewReader(body),
	)
	if err != nil {
		return 0, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+builditToken)
	httpReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("Buildit! returned %s : %s", resp.Status, msg)
	}

	var out BuildRes
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	return out.ID, nil
}

func hasRole(e *handler.CommandEvent, role snowflake.ID) bool {
	member := e.Member()
	if member == nil {
		return false
	}
	return slices.Contains(member.RoleIDs, role)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func handlePing(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasRole(e, roleID) {
		return e.CreateMessage(discord.MessageCreate{
			Content: "You do not have permission to use this command.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	msg := e.CreateMessage(discord.MessageCreate{
		Content: "Pong!"})
	return msg
}

func handleBuild(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasRole(e, roleID) {
		return e.CreateMessage(discord.MessageCreate{
			Content: "You do not have permission to use this command.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	if err := e.DeferCreateMessage(true); err != nil {
		return err
	}

	req := BuildReq{
		GitBranch: data.String("branch"),
		Packages:  data.String("packages"),
		Archs:     data.String("archs"),
	}

	if data.Bool("with-topics") && req.GitBranch != "stable" {
		req.Options = "with-topics"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	id, err := createPipeline(ctx, req)
	if err != nil {
		_, _ = e.CreateFollowupMessage(discord.MessageCreate{
			Content: truncate("BuildIt error: "+err.Error(), 1900),
		})
		return nil
	}

	_, err = e.CreateFollowupMessage(discord.MessageCreate{
		Content: fmt.Sprintf(
			"Pipeline #%d created: follow up at https://buildit.aosc.io/pipelines/%d", id, id),
	})
	return err
}

func handlePR(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasRole(e, roleID) {
		return e.CreateMessage(discord.MessageCreate{
			Content: "You do not have permission to use this command.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	if err := e.DeferCreateMessage(true); err != nil {
		return err
	}

	req := BuildPRReq{
		PR:    data.Int("pr"),
		Archs: data.String("archs"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	id, err := createPRPipeline(ctx, req)
	if err != nil {
		_, _ = e.CreateFollowupMessage(discord.MessageCreate{
			Content: truncate("BuildIt error: "+err.Error(), 1900),
		})
		return nil
	}

	_, err = e.CreateFollowupMessage(discord.MessageCreate{
		Content: fmt.Sprintf(
			"Pipeline #%d created: follow up at https://buildit.aosc.io/pipelines/%d", id, id),
	})
	return err
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("no .env file loaded, using process environment")
	}

	discordToken = os.Getenv("DISCORD_TOKEN")
	builditToken = os.Getenv("BUILDIT_TOKEN")
	guildID = snowflake.GetEnv("DISCORD_GUILD_ID")
	roleID = snowflake.GetEnv("DISCORD_ROLE_ID")

	if discordToken == "" || builditToken == "" || guildID == 0 || roleID == 0 {
		log.Fatal("missing required env: DISCORD_TOKEN, BUILDIT_TOKEN, DISCORD_GUILD_ID, DISCORD_ROLE_ID")
	}

	r := handler.New()
	r.Use(middleware.Go)
	r.Use(middleware.Logger)

	r.SlashCommand("/ping", handlePing)
	r.SlashCommand("/build", handleBuild)
	r.SlashCommand("/pr", handlePR)

	client, err := disgo.New(
		discordToken,
		bot.WithDefaultGateway(),
		bot.WithEventListeners(r),
	)
	if err != nil {
		log.Fatal(err)
	}

	if err := handler.SyncCommands(client, commands, []snowflake.ID{guildID}); err != nil {
		log.Fatal(err)
	}

	defer client.Close(context.Background())

	if err := client.OpenGateway(context.Background()); err != nil {
		log.Fatal(err)
	}

	log.Println("Buildit! bot is running")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
}
