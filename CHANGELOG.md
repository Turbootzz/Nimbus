# Changelog

All notable changes to Nimbus are listed here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and Nimbus uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Dependency updates are left out; the [GitHub releases](https://github.com/Turbootzz/Nimbus/releases) list every pull request.

## [Unreleased]

### Added

- **AI assistants can build and change your dashboard.** With your permission, an AI app that supports MCP creates and edits boards, groups, services, widgets and integrations, and changes the look, in one call that is saved completely or not at all. See [docs/MCP.md](docs/MCP.md#change-the-dashboard). (#342)
- **Undo what an assistant did.** Settings → AI assistants lists its changes of the last 7 days, with undo and redo. (#342)
- **Connect an assistant with only the URL.** Nimbus is now an OAuth server for its own MCP endpoint, with client ID metadata documents (CIMD) and dynamic client registration: enter the URL, sign in, and choose what the app may do. This needs HTTPS, except on localhost. See [docs/MCP.md](docs/MCP.md#connect-with-only-the-url). (#342)

### Changed

- **Pages, boards and groups switch at once, with a short fade.** A page or board you opened before shows what it had right away and refreshes behind that; a board you point at already loads before you click. The spinner only shows when a load takes longer than a moment. With "reduce motion" on in your system there is no fade. (#348)

### Security

- The hidden value of a header in a Custom API widget no longer goes along when the widget is pointed at another host or port. (#342)
- The login session of an integration that logs in, such as Pi-hole or qBittorrent, stays with the address it was made for. Before, a poll at the moment you changed the address could take it along to the new one. (#342)

### Fixed

- A service without a description in the database, which only a write outside Nimbus could leave, no longer makes the service list of its board and the health checks of every user fail. (#345)
- Reordering groups through the API with an ID that is not a UUID answers 400 instead of 500. (#345)

## [2.2.0] - 2026-12-26

Eight more app integrations. Nothing to do when you upgrade: no migrations and no new settings.

### Added

- **More integrations**: Immich, Paperless-ngx, Prowlarr, SABnzbd, Seerr (also Overseerr and Jellyseerr), Speedtest Tracker, Tautulli and Traefik. Imports from other dashboards create them too. See [docs/INTEGRATIONS.md](docs/INTEGRATIONS.md#supported-apps). (#196)

### Fixed

- Groups created at the same moment could get the same position, which left their order to chance. (#321)

## [2.1.1] - 2026-12-08

A security release. Update if you use Google, GitHub, Discord or OIDC sign-in and have public registration on (the default). Reported by [@KoseceMehmet](https://github.com/KoseceMehmet).

### Security

- Signing in with Google, GitHub, Discord or OIDC no longer opens an existing account just because the email address matches. Anyone could register an address with a password of their own before its owner arrived; the owner's first sign-in with a provider then landed in that account, where the other person's password, sessions and API tokens kept working. An account is now only matched by email when a provider made it with a verified address. This needed public registration (on by default) and at least one provider.
- An OAuth sign-in only completes in the browser that started it. A callback link made in one browser could sign whoever opened it in to the link maker's account.
- Changing the URL of an integration to another host or port asks for its credentials again. Before, the saved credentials went along to the new address, so a moment in someone's session was enough to collect their API keys on another host.

### Added

- **Connect a provider** under Settings → Profile: an account with a password connects Google, GitHub, Discord or OIDC while signed in, and signs in with it from then on. See [Existing accounts](docs/CONFIGURATION.md#existing-accounts).

### Changed

- An account with a password can change and reset it, and upload a profile picture, while a provider is connected. Before, the password kept signing in but could not be changed.

### Upgrading from 2.1.0

- **Password accounts and providers.** Signing in with a provider for the first time on an account that has a password now gives "An account with this email already exists". Sign in with the password and connect the provider under Settings → Profile. Accounts that already sign in with a provider are not affected. An account without a password whose address no provider verified needs an admin; see [Existing accounts](docs/CONFIGURATION.md#existing-accounts).
- **Start the sign-in on the address of the redirect URL.** The sign-in is tied to the browser with a cookie, so it has to start on the host that `GOOGLE_REDIRECT_URL` (or the one of your provider) names. Started on another address, such as the server's IP, it ends on the login page with "Sign-in could not be verified"; trying again from there works.
- **Moving an integration.** Enter the API key or password again when you change the host or port of its URL. Another path on the same host, and http on port 80 to https on port 443, keep them.
- **Check accounts that were matched by email before.** If public registration was on, an account with both a provider and a password may have been made by someone else than its owner. An admin lists them with `SELECT email FROM users WHERE provider <> 'local' AND password IS NOT NULL;`. When in doubt, delete the account and let its owner sign in again: a new password alone leaves the other person's session (up to 30 days), API tokens and webhooks in place. For an account you trust, the owner sets a new password with "Forgot password", or an admin clears it, after which only the provider signs in: `UPDATE users SET password = NULL WHERE id = '...';`.

## [2.1.0] - 2026-12-07

Boards, sections, discovery, importers, a public status page, theming, translations, more notification targets, scoped API tokens and an MCP endpoint. Existing users keep their layout, groups and theme until they change them; the language follows their browser (see [Upgrading from 2.0](#upgrading-from-20)).

### Added

- **Boards**: more than one dashboard per user, a board an admin shares read-only with every user, and a kiosk view for wall screens with `?kiosk=1`. Tiles move between boards and search covers every board you see. See [docs/BOARDS.md](docs/BOARDS.md). (#230)
- **Sections**: show groups as stacked sections that collapse, instead of tabs. Choose under Settings → Theme → "Show groups as". (#200)
- **Chips**: a group can show its services as compact chips (icon, name and status dot) for a quick-launch row. (#201)
- **Hover detail**: hover, focus or long-press a tile for its 24h uptime, a sparkline, the last check and the last error. (#202)
- **Canvas layout**: a weather chip in the top bar when you have a weather widget, "Edit layout" in the user menu, a single column on phones, and no flash of the classic layout on first load. (#221)
- **Edit from the dashboard**: in edit mode, the pencil on a tile opens the service form in a dialog. (#271)
- **Docker discovery**: admins get a **Discovered** tray on the Services page that turns containers into services, using `nimbus.*` or `homepage.*` labels, and an optional setting to add labelled containers automatically (off by default). See [docs/INTEGRATIONS.md](docs/INTEGRATIONS.md#docker-discovery). (#224)
- **Import from another dashboard**: Homepage, Homarr 0.x, Homer, Dashy and docker-compose files, with a preview and group mapping under Settings → Export & Import. Passwords and API keys are never copied. (#225)
- **Export and import** your dashboard as one JSON file under Settings → Export & Import, merged into or replacing what you have. Uploaded icons and the wallpaper come along while the file stays under 10 MB; integrations are exported without credentials. (#198)
- **Config file**: set `NIMBUS_CONFIG_FILE` to keep an admin's dashboard in sync with a YAML or JSON file, with `${VAR}` for secrets and an optional read-only lock. See [Config File](docs/CONFIGURATION.md#config-file). (#226)
- **Public status page** at `/status`: an admin shares the status and uptime of one group, no login needed. Off by default. See [Public Status Page](docs/CONFIGURATION.md#public-status-page). (#231)
- **Theming**: presets (Catppuccin Mocha and Latte, Nord, Dracula, Gruvbox Dark and Light, Tokyo Night), fonts (System, Inter and JetBrains Mono, shipped with Nimbus), an icon source (Dashboard Icons or selfh.st), custom CSS and theme files. See [docs/THEMING.md](docs/THEMING.md). (#232)
- **Translations**: Dutch, German, French and Spanish for the dashboard, boards, settings and sign-in pages, machine-made for now (corrections welcome). Nimbus follows the browser's language, or the one picked under Settings → Profile; the public status page stays English. See [docs/TRANSLATING.md](docs/TRANSLATING.md). (#234)
- **Notifications** to ntfy, Gotify, Telegram and Pushover, next to webhooks, Discord and Slack, with a **Verify TLS certificate** toggle for self-signed servers. See [docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md). (#233)
- **Scoped API tokens**: give each token scopes and an optional expiry; requests are rate limited per token. See [API Tokens](docs/CONFIGURATION.md#api-tokens). (#227)
- **MCP endpoint** at `/mcp`: Claude, Open WebUI or another MCP client reads your dashboard with a token that has the `mcp` scope. Setup in [docs/MCP.md](docs/MCP.md). (#228, #229)
- **Installable app (PWA)**: install Nimbus from the user menu; an offline page shows the services from the last sync. Needs HTTPS or localhost. See [docs/PWA.md](docs/PWA.md). (#203)
- **Docker through Portainer**: the Docker integration takes a Portainer environment URL and an API key. (#267)
- **Integration options**: Proxmox VE limited to one node, Uptime Kuma read from a public status page, and up to two extra Home Assistant entities. (#216, #218, #219)
- **SiteWatcher integration**: how many sites are available and unavailable and the 24 hour uptime of the page, read from a public SiteWatcher status page without credentials. See [docs/INTEGRATIONS.md](docs/INTEGRATIONS.md#sitewatcher). (#299)
- **Helm chart** in [`charts/nimbus`](charts/nimbus) with optional built-in PostgreSQL, and a Portainer template and app store listing files in [`distribution/`](distribution/README.md) (not submitted to the stores yet). (#235)

### Changed

- New accounts start with sections on the canvas and glass cards (75% opacity, 12px blur). Existing accounts keep tabs and their card look. (#200, #221)
- **Wallpapers** with the Default theme: see-through cards (under 60% opacity) follow the wallpaper when it is the opposite of your mode, so light mode gets dark glass on a dark wallpaper and dark mode gets light glass on a bright one, instead of grey; the top bar, header and sidebar go with them. Headings and other text straight on the wallpaper lose their box on a picture that is dark or light all over, and get text colours that fit it. The metrics chart uses the theme's colours. See [docs/THEMING.md](docs/THEMING.md#themes). (#306)
- An integration that needs credentials and has none is not contacted until you enter them. (#198)
- Uptime Kuma no longer shows two numbers labelled "Up": metrics mode shows Up, Down and Up share. (#218)
- Home Assistant states without a unit show as text instead of a number. (#219)
- Webhook errors give the reason the server sent (for example `HTTP 400: Bad Request: chat not found`) and no longer contain the URL. (#233)

### Fixed

- Buttons and text that sit directly on a wallpaper, such as Edit, Add Widget and the group tabs, could be unreadable. They get a card surface now. (#270)
- Hover backgrounds never showed, because their colour was not defined. (#270)
- Status and accent-coloured text on a card ("Online", response times, uptime, links) could be unreadable in light mode on a dark wallpaper, or dark mode on a bright one, with cards from 60% up to 100% opacity. With the Default theme such text now moves towards the main text colour; filled status icons, dots and bars keep their colour. (#313)
- Descriptions and hints on a see-through card over a wallpaper could be unreadable. Grey text now moves towards the main text colour as cards get more see-through, and a stale or missing value is also shown in italics. (#305)
- Closing the emoji picker on the edit service page saved the form. (#271)
- On a phone the profile picture in the top bar was squashed when the bar also showed the weather. On a narrow phone the service form was wider than the screen, and on the landing page of a demo instance the name ran into the Nimbus Cloud link. (#311)
- The widget dialog now closes with Esc, keeps keyboard focus inside and returns it to the button that opened it. (#271)
- Uploaded profile pictures did not load. (#293)
- With many group tabs the Add button went out of view; the tabs now scroll by wheel, touch and keyboard. (#293)
- The group dialog closes with Esc and keeps focus inside, and screen readers now read out the label of every switch. (#293)
- The integration form kept the previous app's error after you picked another app. (#293)
- Renaming an integration without authentication cleared its last test result. (#284)
- A service name over 255 characters or an icon over 50 gave a server error instead of a validation message. (#198)
- Behind the bundled nginx every visitor was seen as 127.0.0.1, in the activity log and in the forgot-password limit. (#286)
- `docker-compose.yml` did not pass `PROMETHEUS_API_KEY` to the container. (#286)
- Sign Out in the sidebar now goes through the API client; in the unified image it posted to an address built from `NEXT_PUBLIC_API_URL`, which there is `same-origin`. (#289)
- The docker-compose importer skips a service whose host port Docker picks from a range, instead of linking to a port it may not get. (#292)
- Resizing a tile or moving it to another group could undo an edit of the same service saved at the same moment, and a resize that failed undid such an edit on screen too. (#301)
- Deleting a service, or switching it from an uploaded icon to another kind, deleted the image file while other services, also of other users, still used it. A switch that failed to save deleted it too. (#301)

### Security

- Integrations drop their credentials when a redirect leaves the service (another scheme, host or port; only `http` on port 80 to `https` on port 443 of the same host counts as the same service), and refuse such a redirect when it would carry the request body. (#284)
- Webhooks and notifications refuse a redirect to another scheme, host or port, so their token never follows it. (#233)
- A failed health check no longer stores the request URL in its error, so a key in a service URL's query or user name stays out of the database; integration, widget and webhook errors leave it out too. The upgrade removes the URL from health check errors stored before. (#286)
- Webhooks use the same safe HTTP client as integrations: cloud metadata addresses are blocked and redirects stop after 5. LAN and loopback targets still work. (#233)
- Service URLs must be `http` or `https`. Any scheme, `javascript:` included, was accepted before. (#224)
- Health checks refuse cloud metadata addresses such as 169.254.169.254. LAN addresses stay allowed. (#224)
- The Docker integration is read-only over HTTP too, as it already was over the socket, so a Portainer token can't change anything. (#284)
- Notification tokens are stored encrypted with `ENCRYPTION_KEY` and never sent back to the browser. (#233)
- API tokens are deny-by-default: a token only reaches what its scopes allow, and never acts as an admin. (#227)
- The MCP endpoint gives an assistant service and widget URLs without their query or `user:password@`, and search only matches what is left. (#228)
- Viewers of a shared board never see the `user:password@` or query of its links, the address or credentials of an integration, or the raw error of a widget. (#230)
- Links imported from another dashboard leave out the login and query of their URL, which can hold a password or key, and say so in a warning. (#292)

### Upgrading from 2.0

1. **Back up your database.** Migrations `000035`–`000039` and `000041`–`000043` run on start and only go forward. Your dashboard stays as it was: groups stay tabs, cards keep their look, the theme stays Default, and everything you have moves to a default board called "Home".
2. **API tokens have scopes now.** Existing tokens keep their read access (full tokens also `write:services`), but can no longer reach webhooks, preferences, uploads, widget writes or the live stream, and an admin's token no longer reads other users' Prometheus metrics. No existing token gets the `mcp` scope. Each token is limited to `API_TOKEN_RATE_LIMIT` requests per minute (default 600). See [Tokens created before scopes](docs/CONFIGURATION.md#tokens-created-before-scopes).
3. **Service URLs must be `http` or `https`.** A service with another scheme keeps working and can still be moved, resized or renamed; changing its URL needs an `http` or `https` one.
4. **Redirects to another address lose credentials.** An integration whose URL redirects to another host, port or scheme (apex to `www`, or `http://nas:5000` to `https://nas:5001`) gets a 401 now; plain `http` on port 80 to `https` on port 443 of the same host still keeps them. A webhook or notification URL that redirects to another scheme, host or port, `http` to `https` included, no longer delivers. Use the final URL.
5. **Webhooks use the safe HTTP client.** Cloud metadata addresses are blocked and redirects stop after 5 (was 10). LAN and loopback targets and `HTTP(S)_PROXY` still work.
6. **Public status page on the default group.** Testers who turned it on with a `dev` or `beta` image: when the page shows your default group, it now also lists your ungrouped, monitored services.
7. **The language follows the browser.** A user whose browser prefers Dutch, German, French or Spanish now sees Nimbus in that language. English is one choice away under Settings → Profile → Language.
8. **Bigger image, pages rendered per request.** The Docker image grows by about 17 MB with next-intl's dependencies, and every page is now rendered per request, since the language comes from a cookie and the browser. The offline page stays static.
9. **Optional: config file.** `NIMBUS_CONFIG_FILE`, `NIMBUS_CONFIG_MODE` and `NIMBUS_CONFIG_READONLY` are new. In the default `replace` mode, items missing from the file's lists are removed at the next check, also ones added in the UI. See [Config File](docs/CONFIGURATION.md#config-file).

## [2.0.0] - 2026-10-06

Widgets and integrations. Existing users see no change until they turn something on: the layout stays classic, and there is no wallpaper and no widgets until they add them.

### Added

- **Widgets** sit in the same grid as your services: clock, weather, markdown, bookmarks, iframe, RSS, calendar (Sonarr/Radarr and iCal feeds), and for admins custom API, system stats and Docker containers. See [docs/WIDGETS.md](docs/WIDGETS.md).
- **Integrations**: link a service to an app and its card shows the key numbers. Supported apps: Sonarr, Radarr, qBittorrent, Pi-hole v6, AdGuard Home, Proxmox VE, Jellyfin, Home Assistant, Uptime Kuma, and Docker (admins only). Integrations belong to the user who adds them. See [docs/INTEGRATIONS.md](docs/INTEGRATIONS.md).
- **Live dashboard**: widgets, integrations and service status update over a server-sent event stream instead of polling.
- **Wallpaper**: upload an image or use a URL, with blur, dim, and see-through glass cards on every page.
- **Canvas layout**: the dashboard fills the page under a top bar with a clock, without the sidebar. New users start on it. Existing users keep the classic layout and can switch in Settings → Theme.
- **Status strip**: up to six key numbers from your integrations and custom API widgets at the top of the dashboard, plus an "Operational / N down" pill.
- **Search**: press `/` or Ctrl/⌘+K to find and open a service.
- `dev` and `beta` image tags for testers, with [`docker-compose.dev.yml`](docker-compose.dev.yml) to run them next to a production install.

### Changed

- The separate `nimbus-backend` and `nimbus-frontend` images are no longer published. Use the unified `turboot/nimbus` image; [docs/MIGRATION.md](docs/MIGRATION.md) explains how to switch.

### Fixed

- The gap between the sidebar and the page is gone.

### Security

- Integration credentials are stored encrypted with `ENCRYPTION_KEY`.
- The Docker integration is for admins only, and Nimbus only uses a Docker socket when `DOCKER_SOCKET` is set.

### Upgrading from 1.3

1. **Back up your database.** Migrations `000026` to `000034` run on start and only go forward.
2. **Keep the uploads volume.** `ENCRYPTION_KEY` encrypts integration credentials. The Docker image generates it on first start and stores it in the uploads volume (`uploads/.secrets/generated.env`). If you run Nimbus without Docker, set it yourself with `openssl rand -base64 32`. If the key is lost, integration credentials have to be entered again.
3. **Optional: `DOCKER_SOCKET`.** To use the Docker integration, mount the socket read-only and set `DOCKER_SOCKET` to its path. Otherwise, point the integration at a socket proxy. See [docs/CONFIGURATION.md](docs/CONFIGURATION.md).
4. **Use the `turboot/nimbus` image.** The separate backend and frontend images are no longer published.

## [1.3.1] - 2026-08-20

### Added

- `SMTP_TLS_MODE` (`starttls`, `tls` or `none`) and `SMTP_TLS_SKIP_VERIFY`, so outgoing mail also works with a relay that has no TLS.

### Fixed

- The Postgres image moves a database that an older `postgres:18` image created one level too deep (`PGDATA/data`) back to where it belongs.

## [1.3.0] - 2026-08-05

### Added

- Personal access tokens for using the API from scripts.

## [1.2.3] - 2026-06-28

### Added

- Delete your own account.
- Auto-fetch a service icon from its name or URL.
- Sign in with any OpenID Connect provider (Keycloak, Authentik, Dex and others). Thanks to [@caraar12345](https://github.com/caraar12345).

### Changed

- The OAuth providers share one code path.

### Fixed

- Profile pictures were broken; remote avatar URLs no longer go through image optimization.
- Services lost their group after a card size change.
- Avatar files were left behind on disk when an account was deleted.
- After creating a service you return to the page you started from.
- A non-UUID `:id` in an API path returned a 500 instead of a 400.

## [1.2.2] - 2026-03-24

### Fixed

- The sidebar broke when you closed it and refreshed the page.
- Uploaded icons did not load on local installs because of CORS.

## [1.2.1] - 2026-02-13

### Added

- Password reset by email, with SMTP settings in the environment or the admin panel.
- Support for the hosted Nimbus Cloud: `DISABLE_PUBLIC_REGISTRATION` and an initial admin account from `INITIAL_ADMIN_EMAIL` / `INITIAL_ADMIN_PASSWORD`.

### Changed

- A service is only marked offline for webhook notifications after a configurable number of retries with a delay, to avoid false alarms.
- The desktop sidebar can be collapsed.

## [1.2.0] - 2026-02-03

### Added

- Setup wizard on first start.
- Exclude a service from monitoring.
- Migration guide for the old separate-container compose file.

### Fixed

- A Postgres setup that could lose data after an image update. The database now runs on `turboot/nimbus-postgres:18` with `PGDATA` set, and existing data is moved on start.
- New services did not always land in the chosen group on another device.
- Database passwords with special characters.

## [1.1.0] - 2026-01-22

### Added

- Unified Docker image `turboot/nimbus` with frontend, backend and nginx in one container.
- Service groups.
- Card resizing.
- Dashboard scaling and a list view.
- Webhook notifications when a service goes down or comes back.

### Changed

- Clearer errors when the API can't be reached.

### Fixed

- Uploaded service images were not saved properly.

## [1.0.2] - 2025-12-28

### Added

- Optional landing page.

### Changed

- Simpler self-hosting: fewer environment variables, a shorter `docker-compose.yml`, and new configuration and development guides.

## [1.0.1] - 2025-12-27

### Fixed

- "Remember me" did not work when signing in with OAuth.

## [1.0.0] - 2025-11-19

First stable release.

### Added

- Local accounts with JWT sessions and "remember me", plus sign-in with Google, GitHub or Discord.
- Admin and user roles, with an admin panel to manage users.
- Services with a name, URL, description and icon (emoji, upload or image URL), drag and drop ordering, and a choice to open links in the same or a new tab.
- Health checks with online/offline status, response times, uptime history and graphs. Self-signed certificates and `.local` hosts work.
- Prometheus metrics export with a configurable retention period.
- Light, dark and automatic theme, background image by URL, and accent colors, per user.
- Mobile layout.
- Docker images for amd64 and arm64 with a docker-compose setup on PostgreSQL 18.

[Unreleased]: https://github.com/Turbootzz/Nimbus/compare/v2.2.0...develop
[2.2.0]: https://github.com/Turbootzz/Nimbus/compare/v2.1.1...v2.2.0
[2.1.1]: https://github.com/Turbootzz/Nimbus/compare/v2.1.0...v2.1.1
[2.1.0]: https://github.com/Turbootzz/Nimbus/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/Turbootzz/Nimbus/compare/v1.3.1...v2.0.0
[1.3.1]: https://github.com/Turbootzz/Nimbus/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/Turbootzz/Nimbus/compare/v1.2.3...v1.3.0
[1.2.3]: https://github.com/Turbootzz/Nimbus/compare/v1.2.2...v1.2.3
[1.2.2]: https://github.com/Turbootzz/Nimbus/compare/v1.2.1...v1.2.2
[1.2.1]: https://github.com/Turbootzz/Nimbus/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/Turbootzz/Nimbus/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/Turbootzz/Nimbus/compare/v1.0.2...v1.1.0
[1.0.2]: https://github.com/Turbootzz/Nimbus/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/Turbootzz/Nimbus/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/Turbootzz/Nimbus/releases/tag/v1.0.0
