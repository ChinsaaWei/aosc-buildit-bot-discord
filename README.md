# aosc-buildit-bot-discord

Discord bot for triggering AOSC BuildIt! pipelines.

## Deployment

### Create a Discord bot

Create an application at the Discord Developer Portal and add a bot, then invite the bot to your server.
Copy the bot token for `DISCORD_TOKEN`.

### Configure environment variables

Create a `.env` file:

```env
DISCORD_TOKEN=discord-bot-token
BUILDIT_TOKEN=buildit-api-token
DISCORD_GUILD_ID=AOSCGuildSnowflakeID
DISCORD_ROLE_ID=PackagerRoleSnowflakeID
```

`BUILDIT_TOKEN` is a BuildIt static token.

### Build and run

Requires Go 1.27+ (see `go.mod`).

```bash
go build -o aosc-buildit-bot-discord .
./aosc-buildit-bot-discord
```
