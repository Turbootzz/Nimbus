# Connect AI assistants (MCP)

Nimbus has a [Model Context Protocol](https://modelcontextprotocol.io) endpoint at `/mcp`. Connect an AI app that supports MCP to it, such as ChatGPT, Claude, Codex, Cursor, Gemini CLI, Home Assistant or Open WebUI, and ask things like "what is down?" or "how was Jellyfin's uptime this week?". The assistant reads the answer from your dashboard. If you allow it, it can also build and change the dashboard for you, and you can undo everything it does for 7 days.

Nimbus holds no LLM keys and calls no AI service. It only answers the requests of assistants you connected.

## What an assistant can do

### Read

| Tool | What it returns |
|---|---|
| `list_services` | All services with their status, optionally for one group, and how many are online, offline, unknown and not monitored |
| `get_service_status` | One service (by ID or name) with its latest health checks and their errors |
| `get_uptime` | Uptime percentage and response times over `1h`, `24h`, `7d` or `30d` |
| `search_services` | Services whose name, description, URL or group contains a text |
| `get_widget_data` | Settings and latest data of one widget |
| `list_integrations` | Connected apps and whether their connection works. No URLs, no credentials |
| `list_widget_types` | The types of widgets, their sizes and their settings |
| `list_integration_kinds` | The apps Nimbus can connect to, how to set them up and the numbers they have |
| `recheck_service` | Runs a health check now, for a service that is monitored. Needs `write:services` or `write:dashboard` |

There is also one resource, `nimbus://dashboard`: a short text summary with the status counts, the offline services, the groups, the widgets and the integrations.

Services are reported as the dashboard shows them. A service is `not_monitored` when monitoring is off for it or for its group; its last stored status is stale, so it is not given. Services without a group belong to your default group.

The tools and the resource read your default [board](BOARDS.md) unless a tool gets `board`, see [Boards](#boards).

Everything is limited to the user who owns the token. An assistant sees no more than that user sees in Nimbus, with the same masking of secrets, and nothing of other users.

### Change the dashboard

These tools need the `write:dashboard` scope:

| Tool | What it does |
|---|---|
| `get_dashboard` | Returns everything on your own boards, with IDs and settings |
| `update_dashboard` | Creates, changes and deletes boards, groups, services, widgets and integrations, and changes the look: theme, wallpaper, layout, status strip, custom CSS, language |
| `test_integration` | Tests whether Nimbus can connect to an app |
| `list_changes` | Lists what assistants changed in the last 7 days, the latest 100 changes |
| `undo_change` | Undoes one of those changes, unless that would overwrite newer edits |

- **All or nothing.** One `update_dashboard` call is saved completely or not at all. With `dry_run` it only tells what would change.
- **Same rules as the web UI.** Names, URLs, sizes, limits and custom CSS go through the same checks.
- **Live.** A dashboard that is open in your browser shows the change right away.
- **Your own boards only.** That includes a board you share with everyone. A board of someone else can't be changed.

What stays in the web UI: sharing a board, uploading images (an assistant can use the address of an image), notifications, the public status page, API tokens, users and other admin settings.

If a [config file](CONFIGURATION.md) manages your dashboard and `NIMBUS_CONFIG_READONLY` is on, assistants can't change it either. Without that setting they can, and the next sync puts back what the file manages.

## Undo what an assistant did

**Settings → AI assistants** lists the changes of the last 7 days (the latest 100): which app made it, what it said about it, and what it added, changed or deleted.

- **Undo** puts everything of that change back the way it was, also things that were deleted along with something else. Passwords and keys of a deleted integration come back too.
- **Redo** does an undone change again.
- When you or an assistant edited the same thing later, Nimbus asks before it overwrites that. Edits to other things are never touched, so you can undo an old change and keep newer ones.
- A few things can't be undone while something is in the way, for example a new board you have added tiles to since. Nimbus says what it is.

The uptime history of a deleted service does not come back. Changes you make in the web UI are not in this list.

## Boards

Every tool about services or widgets takes an optional `board`: its name, its address name (`media` for `/board/media`) or its ID. Without it, a tool reads your default board, as before boards existed. The `nimbus://dashboard` resource describes the default board and, when you see more than one, lists the boards by name and address name.

A board an admin shares with everyone can be read by every user's assistant, read-only: `recheck_service` refuses a service on it, and what a failed check ran into is shown as a general error. A board you can't see answers like one that does not exist, and the error lists the boards you can use.

## Find the URL

**Settings → AI assistants** shows the URL to use, with a copy button.

| Setup | URL |
|---|---|
| Docker image (default) | `http://<host>:3000/mcp` |
| Behind your own reverse proxy with HTTPS | `https://nimbus.example.com/mcp` |
| Separate containers (legacy) | `http://<host>:8080/mcp` (the backend) |
| Local development | `http://localhost:8080/mcp` (the backend port) |

A reverse proxy that forwards everything to Nimbus needs no extra rule, as long as it passes on the host name and the scheme, see [Behind a reverse proxy](#behind-a-reverse-proxy). The endpoint answers each request with one JSON response, so there is no long-lived connection to keep open.

## Connect with only the URL

An app that supports sign-in for MCP (OAuth) only needs the URL. It opens Nimbus in your browser, where you sign in as usual, see which app is asking, and choose **Read only** or **Read and change**. For an app that can't prove who it is, **Read only** is selected. The app never sees your password.

What to know first:

- **The URL needs HTTPS**, unless the app runs on the same computer as Nimbus and uses `localhost`. Many apps refuse to sign in to a plain `http://` address on your network. Use HTTPS or [an API token](#connect-with-an-api-token) there.
- **An app that runs on the internet connects from there**, not from your device. ChatGPT and Claude on the web, desktop and mobile work that way: Nimbus must be reachable from the internet over HTTPS for them. An app that runs on your own computer, such as a code editor or a terminal app, also works with a Nimbus that is only on your own network.

Signing in has been tested with Claude Code, Codex CLI and the official MCP client libraries for TypeScript and Go. The other setups below are **untested** and follow the documentation of each app as of December 2026. Please open an issue if a step is off.

### Any app

1. In the settings of the app, look for **MCP servers**, **connectors** or **plugins** and add one.
2. Enter the URL. If the app asks for a type or transport, choose **HTTP** (also called **Streamable HTTP**). If it asks how to sign in, choose **OAuth** and leave the client ID and secret empty.
3. Sign in to Nimbus when the app opens it, and choose what the app may do.

Many code editors and terminal apps read their MCP servers from a file, often `mcp.json`. Most of them share this format:

```json
{
  "mcpServers": {
    "nimbus": {
      "type": "http",
      "url": "https://nimbus.example.com/mcp"
    }
  }
}
```

The app needs OAuth with PKCE. Nimbus supports client ID metadata documents and dynamic client registration, so there is nothing to register by hand. An app can receive the sign-in on an `https://` address, on `localhost`, or on its own scheme: `cursor://`, `vscode://`, `vscode-insiders://`, `windsurf://`, or one with a dot such as `com.example.app:/`.

### ChatGPT

In ChatGPT on the web, open **Plugins**, select the plus button and then **Add custom MCP server**. Enter the URL of Nimbus and choose OAuth. ChatGPT offers this on its Business, Enterprise and Edu plans, and an admin may have to add it.

### Claude (web, desktop and mobile)

1. In Claude, open **Customize → Connectors**, select **Add** and then **Add custom connector**.
2. Enter the URL of Nimbus. Select **Continue** and then **Add**.
3. Select **Connect**, sign in to Nimbus and choose what Claude may do.

On a Team or Enterprise plan an owner adds the connector in the organization settings first. Every member then connects with their own Nimbus account.

### Claude Code

```bash
claude mcp add --transport http nimbus https://nimbus.example.com/mcp
claude mcp login nimbus
```

In Claude Code itself, `/mcp` signs in too. Add `--scope user` to the first command to have Nimbus in every project.

### Codex

```bash
codex mcp add nimbus --url https://nimbus.example.com/mcp
```

This opens Nimbus to sign in. To do that again later, run `codex mcp login nimbus`.

### Cursor

Put the config file above in `~/.cursor/mcp.json`, or in `.cursor/mcp.json` for one project. Cursor then asks you to sign in.

### Gemini CLI

```bash
gemini mcp add --transport http nimbus https://nimbus.example.com/mcp
```

Then run `/mcp auth nimbus` in Gemini CLI to sign in. Add `--scope user` to the command to have Nimbus in every project.

### Home Assistant

The [Model Context Protocol integration](https://www.home-assistant.io/integrations/mcp/) of Home Assistant can use the Nimbus tools in Assist. It signs in with OAuth, but it can't register itself: it asks for a client ID and a client secret. This needs Home Assistant 2026.12 or newer: older versions sign in without PKCE, which Nimbus requires. The setup is **untested** and follows the Home Assistant documentation and source code as of December 2026.

1. Register Home Assistant with Nimbus once:

   ```bash
   curl -s https://nimbus.example.com/api/v1/oauth/register \
     -H "Content-Type: application/json" \
     -d '{"client_name":"Home Assistant","redirect_uris":["https://my.home-assistant.io/redirect/oauth"]}'
   ```

   If you removed the `my` integration from Home Assistant, use `<your Home Assistant URL>/auth/external/callback` as the redirect URI. That URL needs HTTPS.
2. In Home Assistant, open **Settings → Devices & services**, add **Model Context Protocol** and enter the URL of Nimbus.
3. When it asks for credentials, enter the `client_id` from step 1. Nimbus uses no client secret, so enter any text there.
4. Sign in to Nimbus and choose what Home Assistant may do.

Home Assistant uses tools only, so the `nimbus://dashboard` resource is not available there.

### VS Code

Run **MCP: Add Server** from the Command Palette, choose **HTTP** and enter the URL of Nimbus. VS Code opens Nimbus to sign in.

### See and disconnect apps

**Settings → AI assistants** lists the connected apps, what they may do and when they were last used. **Disconnect** stops an app right away. An app that is not used for 90 days is disconnected by itself. To change what an app may do, disconnect it and connect it again. Changing your password does not disconnect apps or stop API tokens: do that here and under **Settings → API Tokens**.

### Behind a reverse proxy

Nimbus tells apps where to sign in at the address they used. For that, your proxy must pass on:

- the `Host` header, with the port if it is not the standard one (in nginx `$http_host`, not `$host`)
- `X-Forwarded-Proto` with `https`

Caddy and Traefik do both on their own. See [HTTPS with Reverse Proxy](CONFIGURATION.md#https-with-reverse-proxy) for nginx.

A proxy that does its own sign-in (Authelia, Authentik, basic auth) blocks apps, because they can't get past it. Let these paths through without that sign-in:

| Path | Used for |
|---|---|
| `/mcp` | The endpoint itself |
| `/.well-known/oauth-protected-resource`, also with `/mcp` behind it | Finding out where to sign in |
| `/.well-known/oauth-authorization-server` | Finding out how to sign in |
| `/api/v1/oauth/token` | Getting and renewing access |
| `/api/v1/oauth/register` | Apps that register themselves |
| `/api/v1/oauth/revoke` | Apps that disconnect themselves |

Your browser opens `/oauth/authorize` and `/api/v1/oauth/authorize`, so these two can stay behind the sign-in of the proxy.

## Connect with an API token

For apps that can't sign in, and for scripts. Create a token and give it to the app as a header.

### Create a token

1. Open **Settings → API Tokens**.
2. Give the token a name, for example `Claude`.
3. Select the **MCP** scope. You can clear the other scopes: `mcp` is enough for every read tool.
4. Optional: select **Change the dashboard** (`write:dashboard`) too if the assistant may change your dashboard. For just `recheck_service`, **Write services** (`write:services`) is enough.
5. Optional: choose when the token expires.
6. Select **Create Token** and copy the token. It starts with `nimbus_` and is shown once.

See [API Tokens](CONFIGURATION.md#api-tokens) for all scopes, expiry and the rate limit.

The examples below use `http://localhost:3000/mcp` and `nimbus_your_token`. Replace both. Check that the token works:

```bash
curl -s http://localhost:3000/mcp \
  -H "Authorization: Bearer nimbus_your_token" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_services","arguments":{}}}'
```

This `curl` check and the `claude mcp add` command for Claude Code have been run against a real Nimbus. The Claude Desktop (`mcp-remote`) snippet follows the documentation of that tool as of November 2026 but is **untested** end to end, and so is the Open WebUI setup. Please open an issue if a step is off.

### Claude Code with a token

```bash
claude mcp add --transport http nimbus http://localhost:3000/mcp \
  --header "Authorization: Bearer nimbus_your_token"
```

Add `--scope user` to have it in every project. Run `/mcp` in Claude Code to check the connection.

To share the server with a team without sharing a token, commit a `.mcp.json` that reads the token from each person's environment:

```json
{
  "mcpServers": {
    "nimbus": {
      "type": "http",
      "url": "http://localhost:3000/mcp",
      "headers": {
        "Authorization": "Bearer ${NIMBUS_TOKEN}"
      }
    }
  }
}
```

### Claude Desktop on your own network

A custom connector in Claude Desktop connects from Anthropic's servers, so it can't reach a Nimbus that is only on your network. A program on your own computer can. `claude_desktop_config.json` only starts local programs, so it needs a small bridge to reach a URL: [`mcp-remote`](https://github.com/geelen/mcp-remote), which runs with Node.js 18 or newer.

Open the Claude menu, then **Settings… → Developer → Edit Config**. That opens the config file (macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`, Windows: `%APPDATA%\Claude\claude_desktop_config.json`). Add:

```json
{
  "mcpServers": {
    "nimbus": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-remote",
        "http://localhost:3000/mcp",
        "--allow-http",
        "--header",
        "Authorization:${NIMBUS_AUTH}"
      ],
      "env": {
        "NIMBUS_AUTH": "Bearer nimbus_your_token"
      }
    }
  }
}
```

- Quit Claude Desktop completely and start it again. The config is only read at startup.
- `--allow-http` lets `mcp-remote` use a plain `http://` URL. Only use that on a network you trust, and remove the line when the URL is `https://`.
- The header has no space after the colon on purpose: Claude Desktop on Windows breaks arguments that contain spaces. The space lives in `NIMBUS_AUTH` instead.

### Open WebUI

Open WebUI 0.6.31 or newer talks to the endpoint directly. Only an administrator can add it.

1. Open **Settings → Integrations** in the admin section (older versions call it **Admin Settings → External Tools** or **Tool Servers**).
2. Under **External Tool Servers**, select **+ Add Connection**.
3. Set **Type** to **MCP (Streamable HTTP)**. Do not leave it on OpenAPI.
4. Enter the URL. From an Open WebUI container, `localhost` is the container itself: use the address of the Nimbus host or its container name, for example `http://nimbus:3000/mcp`.
5. Set **Auth** to **Bearer** and paste the token as the key (the name of this option is not confirmed against the Open WebUI documentation).
6. Save. Restart Open WebUI if it asks for it.

### Other clients with a token

Any client that supports the **Streamable HTTP** transport and can send a header works:

- URL: `http://<host>:3000/mcp`
- Header: `Authorization: Bearer nimbus_your_token`

Clients that only start local programs (stdio) can use `mcp-remote` as in the Claude Desktop example. The endpoint does not offer the older SSE transport.

## Example prompts

- "What is down right now?"
- "How was Jellyfin's uptime this week?"
- "Which of my services are slowest?"
- "Is anything in the Media group offline?"
- "Why is Sonarr failing its health check?"
- "Are all my integrations still connected?"
- "What does my weather widget show?"
- "Check Pi-hole again." (needs `write:services` or `write:dashboard`)

With `write:dashboard`:

- "Here is my docker-compose.yml. Make a dashboard for it: sort the apps into groups and give them icons."
- "Make a board called Media with Plex, Sonarr and Radarr, and show how many items are missing on the tiles."
- "Put the weather for Utrecht and my calendar at the top."
- "Give my dashboard a calm dark look with a mountain wallpaper."
- "Which services have been offline all week? Remove them after I say yes."
- "Undo what you just did."

## Security notes

- **Read-only by default.** A token with only the `mcp` scope can read and nothing else. Changing the dashboard needs `write:dashboard` on the same token.
- **`mcp` is not API access.** The scope opens `/mcp` only. To use the REST API the token needs the other scopes.
- **No secrets.** Credentials of integrations are never returned. Secrets in widget settings are masked like they are in the web UI, and URLs lose their query string and user info, where keys often live. The URLs and options of integrations are only shown to an assistant that may change the dashboard.
- **Saved keys stay with their app.** An assistant can write a password or key but never read one. When it points an integration or a Custom API widget at another host, the saved key is not sent there; it has to be entered again.
- **Shared boards are visible to everyone.** What an assistant puts on a board you share is seen by every user of your Nimbus. It is told to ask you first. It can not share a board itself.
- **Rather not give an assistant your keys?** Then it creates the integration without them, and you enter them under **Settings → Integrations**. What you type in a chat goes to the AI provider.
- **The assistant sees your dashboard.** Service names, URLs, descriptions and widget content go to the AI provider of the client you connect. Use a local model if that matters to you.
- **Text from your apps is data.** Widget content such as RSS items or calendar entries comes from outside. Nimbus tells clients to treat it as data, but an assistant can still be tricked by it. Let your client ask before it runs `update_dashboard`, look at what changed under **Settings → AI assistants**, and be careful with assistants that can also act on other tools.
- **Keep it on your network.** `/mcp` is as reachable as Nimbus itself. On a LAN that is fine. If Nimbus is reachable from the internet, use HTTPS: a token sent over plain HTTP can be read on the way.
- **Reverse proxy.** `/mcp` needs the `Authorization` header to arrive unchanged. A proxy that does its own sign-in (Authelia, Authentik, basic auth) in front of `/mcp` blocks MCP clients; exclude that path there. The token still protects it.
- **One token per client.** Then you can revoke a single client under **Settings → API Tokens**, and "last used" shows which ones are in use. Set an expiry for tokens you hand out for a short time.
- **Signing in gives access to `/mcp` only.** An app you connect with only the URL gets its own access, never your password or your session, and it can't use the REST API with it. It lasts an hour and is renewed for as long as the app uses it.
- **Look before you connect.** The page that asks for your permission shows where the app is from and where it takes you back to. Select **Cancel** when you did not just start connecting an app yourself.
- **Rate limit.** Each token may make `API_TOKEN_RATE_LIMIT` requests per minute (default 600). Above that the endpoint answers `429`.

## Troubleshooting

| Answer | Cause |
|---|---|
| `401` | Not signed in, a wrong, revoked or expired token, or the header did not arrive (check your reverse proxy) |
| The app can't find the sign-in, or says that the resource or issuer does not match | Open `https://nimbus.example.com/.well-known/oauth-protected-resource` with your own host, without `/mcp`. `resource` must be exactly the URL you entered in the app, with `/mcp`. If the host, port or `https` is off, see [Behind a reverse proxy](#behind-a-reverse-proxy) |
| The app refuses a token endpoint without HTTPS | See [Connect with only the URL](#connect-with-only-the-url) |
| "This app can't be connected" | Nimbus does not know the app or its address, or can't read the app's description on its website: that needs a connection from Nimbus to the internet. The page says which |
| `403` | The token has no `mcp` scope. Create a new token with it; scopes of an existing token cannot be changed |
| `404` or a web page | The request reached the frontend. Check that the path is exactly `/mcp` and, with separate containers, that the URL points at the backend |
| `413` | The request is larger than 1 MB |
| `405` | The client sent `GET`. That is normal for clients probing for a stream; they continue with `POST` |
| `429` | Rate limit. Wait a minute or raise `API_TOKEN_RATE_LIMIT` |
| "this connection can only read" | The tool needs a token that also has `write:dashboard` |
| "this connection is read-only" | `recheck_service` needs a token that also has `write:services` or `write:dashboard` |
| "nothing was undone, because ..." | Newer edits are in the way. Look at it under **Settings → AI assistants**, where you can overwrite them |
| "monitoring is disabled for ..." | `recheck_service` only checks a monitored service. Turn monitoring on for the service and its group |
