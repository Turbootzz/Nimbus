import type { Language } from '@/i18n/locale'

// User types
export interface User {
  id: string
  email: string
  name: string
  role: 'admin' | 'user'
  provider: 'local' | 'google' | 'github' | 'discord' | 'oidc'
  avatar_url?: string
  email_verified: boolean
  // The account signs in with a password, also next to a provider
  has_password?: boolean
  last_activity_at?: string
  created_at: string
  updated_at?: string
  // Set when this user's dashboard comes from a config file (NIMBUS_CONFIG_FILE)
  config_file?: ConfigFileStatus
}

// What the config file locks for its owner
export interface ConfigFileStatus {
  // Groups, services, widgets and integrations can't be edited
  read_only: boolean
  // The look and layout settings can't be edited either
  preferences: boolean
}

// Auth types
export interface LoginRequest {
  email: string
  password: string
}

export interface RegisterRequest {
  name: string
  email: string
  password: string
}

export interface AuthResponse {
  token: string
  user: User
}

// Service types
export type IconType = 'emoji' | 'image_upload' | 'image_url'
// 1x2 (narrow and tall) is for widgets only
export type CardSize = '1x1' | '2x1' | '1x2' | '2x2'
export type CardScale = 'small' | 'medium' | 'large'
export type ViewMode = 'grid' | 'list'

// Board types. A board is one dashboard: its own groups, services and
// widgets. Every user has a default board (/dashboard).
export interface Board {
  id: string
  name: string
  slug: string // /board/<slug>
  position: number
  is_default: boolean
  is_shared: boolean // every user sees it; only its owner edits it
  visibility: 'all'
  owned: boolean // false for a board someone else shares
  can_edit: boolean
}

// Omitted fields keep their value. Without a slug a new board gets one from
// its name.
export interface BoardRequest {
  name?: string
  slug?: string
  is_shared?: boolean
}

// What a viewer of a shared board learns about an integration on it: enough
// to label its numbers (see kpisForIntegration). kpis are its kind's, as a
// viewer may not get an admin-only kind from /integrations/kinds.
export interface BoardIntegration {
  id: string
  kind: string
  options: Record<string, boolean>
  kpis?: Kpi[]
}

export interface Service {
  id: string
  board_id?: string
  name: string
  url: string
  icon?: string
  icon_type: IconType
  icon_image_path?: string
  description?: string
  status: 'online' | 'offline' | 'unknown'
  response_time?: number
  position: number
  card_size: CardSize
  group_id?: string
  integration_id?: string // linked app whose KPIs the tile shows
  monitoring_enabled: boolean
  created_at: string
  updated_at?: string
}

export interface ServiceCreateRequest {
  name: string
  url: string
  icon?: string
  icon_type?: IconType
  icon_image_path?: string
  description?: string
  card_size?: CardSize
  group_id?: string
  board_id?: string // the default board when omitted
  integration_id?: string
  monitoring_enabled?: boolean
}

export interface ServiceUpdateRequest {
  name?: string
  url?: string
  icon?: string
  icon_type?: IconType
  icon_image_path?: string
  description?: string
  card_size?: CardSize
  group_id?: string
  board_id?: string // another board moves the service there, ungrouped
  integration_id?: string // '' unlinks, omitted keeps the link
  monitoring_enabled?: boolean
}

export interface ServicePosition {
  id: string
  position: number
}

export interface ServiceReorderRequest {
  services: ServicePosition[]
}

// Integration types (connections to apps like Sonarr)
export type IntegrationAuthType = 'none' | 'api_key' | 'basic' | 'token'

export interface Kpi {
  key: string
  label: string
  unit?: string
  option?: string // only applies when the integration has this option set
  without?: string // only applies when the integration has this option not set
}

// A setting of a kind, shown as a text field in the integration form
export interface IntegrationOption {
  key: string
  label: string
  help?: string
  placeholder?: string
  type?: 'number' // text when left out; the value is text either way
  required?: boolean
  max_length?: number
  pattern?: string // the whole value must match
}

// A kind of app Nimbus can connect to, from GET /integrations/kinds
export interface IntegrationKindMeta {
  kind: string
  name: string
  icon?: string // dashboard-icons slug
  default_port?: number
  auth_types: IntegrationAuthType[] // first one is the default
  kpis?: Kpi[]
  options?: IntegrationOption[]
  url_hint?: string // example URL for the form
  hint?: string // extra help under the URL
  admin_only?: boolean // only listed for admins
}

// Never contains credentials, only whether they are set
export interface Integration {
  id: string
  kind: string
  name: string
  base_url: string
  auth_type: IntegrationAuthType
  has_credentials: boolean
  verify_tls: boolean
  options: Record<string, unknown>
  refresh_seconds: number
  last_test_at: string | null
  last_test_ok: boolean | null
  last_error: string | null
  created_at: string
  updated_at: string
}

export interface IntegrationCredentials {
  api_key?: string
  username?: string
  password?: string
  token?: string
}

// On update, omitted fields (including credentials) keep their value
export interface IntegrationRequest {
  kind?: string
  name?: string
  base_url?: string
  auth_type?: IntegrationAuthType
  credentials?: IntegrationCredentials
  verify_tls?: boolean
  options?: Record<string, string>
  refresh_seconds?: number
}

export interface IntegrationTestResult {
  ok: boolean
  error?: string
  latency_ms: number
}

// Payload of an integration snapshot
export interface IntegrationPayload {
  kpis?: Record<string, number | string>
  // Labels and units from live data, for KPIs of the kind by key
  kpi_defs?: Kpi[]
}

// Widget types (dashboard tiles that are not links)
export interface Widget {
  id: string
  board_id?: string
  type: string
  title: string
  group_id: string | null
  integration_id: string | null
  config: Record<string, unknown>
  card_size: CardSize
  position: number
  refresh_seconds: number
  enabled: boolean
  created_at: string
  updated_at: string
}

// Metadata of a widget type, from GET /widgets/types
export interface WidgetTypeMeta {
  type: string
  name: string
  category: string
  default_size: CardSize
  allowed_sizes: CardSize[]
  static: boolean
  integration_kinds?: string[]
  min_refresh_seconds?: number
  default_refresh_seconds?: number
  config_integration_kinds?: string[] // kinds the config lists (calendar)
  admin_only?: boolean // only listed for admins
}

export interface WidgetCreateRequest {
  type: string
  title?: string
  group_id?: string
  board_id?: string // the default board when omitted
  integration_id?: string
  config?: Record<string, unknown>
  card_size?: CardSize
}

// Omitted fields keep their value; '' clears group_id
export interface WidgetUpdateRequest {
  title?: string
  group_id?: string
  board_id?: string // another board moves the widget there, ungrouped
  integration_id?: string
  config?: Record<string, unknown>
  card_size?: CardSize
  refresh_seconds?: number
  enabled?: boolean
}

// Configs of the static widget types (validated by the backend)
export interface ClockWidgetConfig {
  timezone: string // IANA name; empty uses the browser's zone
  hour12: boolean
  show_seconds: boolean
  date_format: 'none' | 'short' | 'long'
}

export interface NoteWidgetConfig {
  content: string // markdown
}

export interface Bookmark {
  name: string
  url: string
  icon: string // emoji or image URL
}

export interface BookmarksWidgetConfig {
  items: Bookmark[]
}

// The embed fills its card; there is no height setting
export interface EmbedWidgetConfig {
  url: string
}

export interface WeatherWidgetConfig {
  latitude?: number
  longitude?: number
  location: string // name shown on the tile
  units: 'metric' | 'imperial'
}

export interface WeatherDay {
  date: string // YYYY-MM-DD
  weather_code: number
  max: number
  min: number
}

// Payload of a weather snapshot; weather codes are WMO codes
export interface WeatherPayload {
  temperature: number
  feels_like: number
  weather_code: number
  wind_speed: number
  is_day: boolean
  temperature_unit: string
  wind_unit: string
  daily: WeatherDay[]
}

export interface CustomApiHeader {
  name: string
  value: string // never returned: a saved value comes back as ********
}

export interface CustomApiField {
  label: string
  path: string // e.g. data.items[0].name or items.length
  unit: string
}

export interface CustomApiWidgetConfig {
  url: string
  headers: CustomApiHeader[]
  fields: CustomApiField[]
  verify_tls: boolean
}

// Values keyed by field label
export interface CustomApiPayload {
  kpis: Record<string, number | string | boolean | null>
  missing?: string[] // labels whose path found nothing
}

export interface RssWidgetConfig {
  feeds: string[]
  limit: number // items shown, newest first
  verify_tls: boolean
}

export interface RssItem {
  title: string
  link?: string // http(s) only
  date?: string // RFC 3339
  source: string // feed title
}

export interface RssPayload {
  items: RssItem[]
  failed?: string[] // feeds that could not be loaded while others could
}

export interface SystemStatsWidgetConfig {
  disk_path: string
}

export interface SystemStatsPayload {
  cpu_percent: number
  memory_percent: number
  memory_used: number // bytes
  memory_total: number
  disk_percent: number
  disk_used: number
  disk_total: number
  uptime_seconds: number
}

export interface DockerContainersWidgetConfig {
  hide_stopped: boolean
}

export interface DockerContainer {
  id: string // short id
  name: string
  image: string
  state: string // running, exited, paused, ...
  status: string // e.g. "Up 3 days"
}

export interface DockerContainersPayload {
  containers: DockerContainer[]
  running: number
  total: number // includes hidden stopped containers
}

export interface CalendarWidgetConfig {
  integrations: string[] // Sonarr and Radarr ids
  ical_urls: string[]
  days: number // how far ahead the agenda goes
  verify_tls: boolean
}

export interface CalendarEvent {
  title: string
  start: string // RFC 3339, or YYYY-MM-DD when all day
  all_day: boolean
  source: number // index in sources
}

export interface CalendarPayload {
  from: string // YYYY-MM-DD, the 1st of the month shown
  sources: { name: string; kind: string }[]
  events: CalendarEvent[]
  failed?: string[]
}

// Latest data of a polled widget or integration (GET /dashboard/data and
// the snapshot event of /dashboard/stream)
export interface Snapshot {
  source_kind: 'widget' | 'integration'
  source_id: string
  payload: unknown // last good result, null before the first success
  error?: string // latest fetch failed
  fetched_at: string
  stale: boolean // payload is older than it should be
}

// service_status event of /dashboard/stream, sent after each health check
export interface ServiceStatusEvent {
  id: string
  status: Service['status']
  response_time?: number
}

// Services and widgets share one grid and one position space
export type Tile =
  | { kind: 'service'; id: string; position: number; service: Service }
  | { kind: 'widget'; id: string; position: number; widget: Widget }

export interface TilePosition {
  id: string
  kind: Tile['kind']
  position: number
}

export interface TileReorderRequest {
  tiles: TilePosition[]
}

// Group types
// cards: full tiles; chips: one-line links for a quick-launch group
export type TileStyle = 'cards' | 'chips'

export interface Group {
  id: string
  board_id?: string
  name: string
  color: string
  position: number
  is_default: boolean
  monitoring_enabled: boolean
  tile_style?: TileStyle // cards when missing
  created_at: string
  updated_at?: string
}

export interface GroupCreateRequest {
  name: string
  board_id?: string // the default board when omitted
  color?: string
  monitoring_enabled?: boolean
  tile_style?: TileStyle
}

export interface GroupUpdateRequest {
  name?: string
  color?: string
  monitoring_enabled?: boolean
  tile_style?: TileStyle
}

export interface GroupPosition {
  id: string
  position: number
}

export interface GroupReorderRequest {
  groups: GroupPosition[]
}

// Health check types
export interface HealthCheck {
  service_id: string
  status: 'online' | 'offline'
  response_time?: number
  timestamp: string
  error?: string
}

// Theme types
export interface Theme {
  mode: 'light' | 'dark' | 'auto'
  background?: string
  accent_color?: string
}

// The values are listed in lib/theme-presets.ts
export type ThemePreset =
  | 'default'
  | 'catppuccin-mocha'
  | 'catppuccin-latte'
  | 'nord'
  | 'dracula'
  | 'gruvbox-dark'
  | 'gruvbox-light'
  | 'tokyo-night'
export type ThemeFont = 'default' | 'system' | 'inter' | 'jetbrains-mono'
export type IconSource =
  'dashboard-icons-svg' | 'dashboard-icons-png' | 'dashboard-icons-webp' | 'selfhst'

export interface UserPreferences {
  theme_mode: 'light' | 'dark' | 'auto'
  theme_background?: string
  theme_accent_color?: string
  open_in_new_tab: boolean
  enable_card_resizing: boolean
  enable_service_grouping: boolean
  card_scale: CardScale
  view_mode: ViewMode
  wallpaper_blur: number // px, 0-20
  wallpaper_dim: number // %, 0-80
  card_opacity: number // %, 0-100
  card_blur: number // px, 0-40
  layout_mode: LayoutMode
  group_display: GroupDisplay | null // null follows the layout
  status_strip: StatusStrip
  theme_preset?: ThemePreset
  theme_font?: ThemeFont
  kpi_mono?: boolean // monospace KPI labels
  icon_source?: IconSource
  custom_css?: string
  language?: Language | null // null follows the browser
  updated_at?: string
}

// One KPI of an integration, or one value of a custom API widget (kpi is
// then the field label)
export interface StatusChip {
  source: 'integration' | 'widget'
  id: string
  kpi: string
}

// A chip the user can pick, with what the strip shows for it
export interface ChipOption {
  chip: StatusChip
  label: string // e.g. "Pi-hole · Blocked"
  unit?: string
}

// Row of KPI chips at the top of the dashboard
export interface StatusStrip {
  enabled: boolean
  chips: StatusChip[] // at most 6
}

// classic: sidebar and stats cards; canvas: full-bleed dashboard with a top bar
export type LayoutMode = 'classic' | 'canvas'

// tabs: one group at a time; sections: all groups stacked under a header
export type GroupDisplay = 'tabs' | 'sections'

export interface PreferencesUpdateRequest {
  theme_mode?: 'light' | 'dark' | 'auto'
  theme_background?: string | null
  theme_accent_color?: string | null
  open_in_new_tab?: boolean
  enable_card_resizing?: boolean
  enable_service_grouping?: boolean
  card_scale?: CardScale
  view_mode?: ViewMode
  wallpaper_blur?: number
  wallpaper_dim?: number
  card_opacity?: number
  card_blur?: number
  layout_mode?: LayoutMode
  group_display?: GroupDisplay
  status_strip?: StatusStrip
  theme_preset?: ThemePreset
  theme_font?: ThemeFont
  kpi_mono?: boolean
  icon_source?: IconSource
  custom_css?: string // "" clears it
  language?: Language | null // null: follow the browser
}

// API response types
export interface ApiError {
  message: string
  code?: string
  details?: unknown
  // Per-field validation messages, keyed by the request field name
  fields?: Record<string, string>
}

export interface ApiResponse<T> {
  data?: T
  error?: ApiError
  message?: string
}

// Paginated response for admin user list
export interface PaginatedUsersResponse {
  users: User[]
  total: number
  page: number
  total_pages: number
  limit: number
}

// Query params for user filtering
export interface UserFilterParams {
  search?: string
  role?: 'admin' | 'user' | ''
  page?: number
  limit?: number
}

// Metrics and monitoring types
export interface StatusLog {
  id: string
  service_id: string
  status: 'online' | 'offline' | 'unknown'
  response_time?: number
  error_message?: string
  checked_at: string
}

export interface MetricDataPoint {
  timestamp: string
  check_count: number
  online_count: number
  uptime_percentage: number
  avg_response_time: number
}

export interface TimeRange {
  start: string
  end: string
}

export interface MetricsResponse {
  service_id: string
  time_range: TimeRange
  uptime_percentage: number
  total_checks: number
  online_count: number
  offline_count: number
  avg_response_time: number
  min_response_time: number
  max_response_time: number
  data_points: MetricDataPoint[]
  last_checked_at?: string // latest check, also when older than the range
  last_error?: string // latest failed check within the range
  last_error_at?: string
}

export type TimeRangeOption = '1h' | '6h' | '24h' | '7d' | '30d'

// OAuth types
export type OAuthProvider = 'google' | 'github' | 'discord' | 'oidc'

export interface OAuthProviderConfig {
  name: OAuthProvider
  enabled: boolean
  displayName: string
  icon: string
}

export interface OAuthProviderStatus {
  name: string
  enabled: boolean
  configure: boolean
}

// Webhook types
export type WebhookFormat =
  'generic' | 'discord' | 'slack' | 'ntfy' | 'gotify' | 'telegram' | 'pushover' | 'wxpusher'

// Non-secret settings of a notification target
export interface WebhookOptions {
  priority?: number // ntfy: 1-5
  chat_id?: string // Telegram
}

// Secrets are write-only: the API never returns them
export interface WebhookCredentials {
  token?: string
  user_key?: string // Pushover
}

export interface WebhookTriggers {
  on_offline: boolean
  on_online: boolean
}

export interface Webhook {
  id: string
  name: string
  url: string
  enabled: boolean
  triggers: WebhookTriggers
  format: WebhookFormat
  options?: WebhookOptions
  has_credentials?: boolean
  verify_tls?: boolean
  retry_count: number
  retry_delay_seconds: number
  last_triggered_at?: string
  last_success_at?: string
  consecutive_failures: number
  total_sent: number
  total_failed: number
  created_at: string
  updated_at: string
}

export interface WebhookCreateRequest {
  name: string
  url?: string // omitted for targets with a fixed API endpoint
  enabled?: boolean
  triggers?: WebhookTriggers
  format?: WebhookFormat
  options?: WebhookOptions
  credentials?: WebhookCredentials
  verify_tls?: boolean // false allows a self-signed certificate
  retry_count?: number
  retry_delay_seconds?: number
}

export interface WebhookUpdateRequest {
  name?: string
  url?: string
  enabled?: boolean
  triggers?: WebhookTriggers
  format?: WebhookFormat
  options?: WebhookOptions
  credentials?: WebhookCredentials // omitted keeps the stored secrets
  verify_tls?: boolean
  retry_count?: number
  retry_delay_seconds?: number
}

export interface WebhookLog {
  id: string
  webhook_id: string
  service_id: string
  service_name: string
  old_status: string
  new_status: string
  success: boolean
  status_code?: number
  error_message?: string
  response_time_ms?: number
  created_at: string
}

export interface WebhookTestResult {
  success: boolean
  message?: string
  status_code?: number
  response_time_ms?: number
  error?: string
}

// API token types (personal access tokens)
export type ApiTokenScope =
  'read:services' | 'read:metrics' | 'read:widgets' | 'write:services' | 'mcp' | 'write:dashboard'

export interface ApiToken {
  id: string
  name: string
  token_prefix: string
  scopes: ApiTokenScope[]
  read_only: boolean // derived: no write:services scope
  last_used_at: string | null
  expires_at: string | null
  created_at: string
}

export interface ApiTokenCreateRequest {
  name: string
  scopes: ApiTokenScope[]
  expires_at?: string // ISO timestamp; omit for a token that never expires
}

export interface ApiTokenCreateResponse {
  token: string
  api_token: ApiToken
}

// An AI app that asks to connect to /mcp
export interface ConnectRequest {
  app_name: string
  app_host: string // where the app proved to be from; "" when it proved nothing
  return_host: string // where the browser goes next
  local: boolean // that is an app on the user's own device
  write: boolean // it asks to change the dashboard
  email: string // who is signed in
}

export interface ConnectedApp {
  id: string
  name: string
  host: string
  verified: boolean // host is the app's own, not only where the browser went
  write: boolean
  created_at: string
  last_used_at: string | null
}

// Password reset types
export interface ForgotPasswordRequest {
  email: string
}

export interface ResetPasswordRequest {
  token: string
  new_password: string
}

export interface ChangePasswordRequest {
  current_password: string
  new_password: string
}

export interface SMTPStatusResponse {
  configured: boolean
  source: 'env' | 'database' | 'none'
}

export type SMTPTLSMode = 'starttls' | 'tls' | 'none'

export interface UpdateSMTPSettingsRequest {
  smtp_host: string
  smtp_port: string
  smtp_username: string
  smtp_password: string
  smtp_from_email: string
  smtp_from_name: string
  smtp_enabled: string
  smtp_tls_mode: string
  smtp_tls_skip_verify: string
}

// Setup types
export interface SetupStatusResponse {
  needs_setup: boolean
}

export interface RegistrationStatusResponse {
  enabled: boolean
}

// System settings types
export interface SystemSetting {
  key: string
  value: string
  updated_at: string
  updated_by?: string
}

export interface SystemSettingsResponse {
  settings: SystemSetting[]
}

export interface UpdateSettingRequest {
  value: string
}

// Dashboard export/import (docs/CONFIGURATION.md describes the document)
export type ImportMode = 'merge' | 'replace'

export interface DashboardDocument {
  version: number
  // Uploaded images an export left out because they were missing or too large
  omitted_images?: number
  [key: string]: unknown
}

export interface ImportCount {
  created: number
  removed: number
}

// The parts of a dashboard document the import wizard shows and maps
export interface DocumentGroup {
  ref?: string
  name: string
  default?: boolean
  [key: string]: unknown
}

export interface DocumentService {
  name: string
  url: string
  group_ref?: string
  integration_ref?: string
  [key: string]: unknown
}

export interface DocumentIntegration {
  ref?: string
  kind: string
  name: string
  base_url: string
  [key: string]: unknown
}

export interface DocumentWidget {
  type: string
  group_ref?: string
  [key: string]: unknown
}

export interface ConvertedDocument extends DashboardDocument {
  groups: DocumentGroup[]
  services: DocumentService[]
  integrations: DocumentIntegration[]
  widgets: DocumentWidget[]
}

// Other dashboards whose config can be converted
export type ImportFormat = 'homepage' | 'homarr' | 'homer' | 'dashy' | 'compose'

// A converted config: the document to import and what was left out
export interface ConvertResult {
  format: ImportFormat
  document: ConvertedDocument
  warnings: string[]
}

// What the user sees of a changed item (fieldNames in dashboard_changes.go)
export type AssistantChangeField =
  | 'name'
  | 'address'
  | 'icon'
  | 'description'
  | 'position'
  | 'size'
  | 'group'
  | 'board'
  | 'integration'
  | 'credentials'
  | 'monitoring'
  | 'style'
  | 'theme'
  | 'wallpaper'
  | 'tiles'
  | 'layout'
  | 'status_strip'
  | 'custom_css'
  | 'language'
  | 'settings'

// What an AI assistant did to one item. fields say what changed on an item
// that already existed.
export interface AssistantItemChange {
  kind: 'board' | 'group' | 'integration' | 'service' | 'widget' | 'preferences'
  id: string
  name: string
  action: 'created' | 'changed' | 'deleted'
  fields?: AssistantChangeField[]
}

// One change an AI assistant made to the dashboard
export interface AssistantChange {
  id: string
  client: string // the app that made it
  note: string // what the assistant said about it
  items: AssistantItemChange[]
  created_at: string
  undone_at: string | null
  expires_at: string // when it can't be undone anymore
}

// Why undoing a change asks first, or can't
export interface AssistantChangeConflict {
  kind: AssistantItemChange['kind'] | ''
  name: string
  reason: 'changed' | 'in_use' | 'board_not_empty' | 'slug_taken' | 'limit'
  blocking: boolean // can't be forced
}

export interface ImportSummary {
  mode: ImportMode
  dry_run: boolean
  groups: ImportCount
  services: ImportCount
  widgets: ImportCount
  integrations: ImportCount
  preferences: boolean
  needs_credentials: number
  needs_secrets: number
  custom_css?: string // the custom CSS a replace applies
  // Set by a replace while the public status page shows one of the user's
  // groups: kept when the file has a group with that name, which it then shows
  status_page?: { group: string; kept: boolean }
}

// One problem in an imported document, e.g. path "services[2].url"
export interface ImportIssue {
  path: string
  message: string
}

// =====================================// Docker discovery
// ============================================

// A container that can become a service. Every text field comes from
// container labels: render it as plain text only.
export interface DiscoveredContainer {
  key: string // stable across re-creates: "<integration id>/<container name>"
  integration_id: string
  integration_name: string
  container: string
  image: string
  state: string
  enabled: boolean // labelled nimbus.enable=true
  name: string
  url: string
  url_guessed: boolean // from a published port, not from a label
  icon_url: string
  group: string
  description: string
  integration?: DiscoveredIntegration // asked for with nimbus.widget
  ignored: boolean
}

// An integration to set up; credentials are entered in the integration form
export interface DiscoveredIntegration {
  kind: string
  name: string
  base_url: string
}

// Where the Discovered tray leaves an integration for the integration form.
// sessionStorage, not the address: a link from elsewhere can't fill the form.
export const INTEGRATION_PREFILL_KEY = 'nimbus:integration-prefill'

export interface DiscoveryResponse {
  integrations: number // Docker integrations that were read
  containers: DiscoveredContainer[]
  errors: { integration_id: string; integration_name: string; error: string }[]
}

export interface DiscoveryAddRequest {
  key: string
  name: string
  url: string
  icon_url?: string
  group?: string
  description?: string
}

// Public status page: the admin configuration
export interface StatusPageSettings {
  enabled: boolean
  group_id: string
  title: string
  logo: string // File name of an uploaded service icon, or empty
  show_links: boolean
}

export type StatusPageOverall = 'operational' | 'degraded' | 'outage' | 'unknown'

// One row of the public status page. Uptime values are percentages; null
// means there were no checks in that period.
export interface PublicStatusService {
  name: string
  icon: string
  icon_type: 'emoji' | 'image_upload' | 'image_url'
  icon_image_path?: string
  status: 'online' | 'offline' | 'unknown'
  url?: string // Only when the admin shows links
  uptime_24h: number | null
  uptime_7d: number | null
  bars_24h: (number | null)[]
  bars_7d: (number | null)[]
}

// What anonymous visitors get from GET /public/status
export interface PublicStatusPage {
  title: string
  logo?: string
  overall: StatusPageOverall
  updated_at: string
  services: PublicStatusService[]
}
