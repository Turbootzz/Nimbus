import type {
  AssistantChange,
  LoginRequest,
  RegisterRequest,
  AuthResponse,
  User,
  Service,
  Board,
  BoardRequest,
  BoardIntegration,
  ServiceCreateRequest,
  ServiceUpdateRequest,
  ServiceReorderRequest,
  Group,
  GroupCreateRequest,
  GroupUpdateRequest,
  GroupReorderRequest,
  ApiResponse,
  HealthCheck,
  UserPreferences,
  PreferencesUpdateRequest,
  PaginatedUsersResponse,
  UserFilterParams,
  OAuthProvider,
  OAuthProviderStatus,
  Webhook,
  WebhookCreateRequest,
  WebhookUpdateRequest,
  WebhookLog,
  WebhookTestResult,
  ApiToken,
  ApiTokenCreateRequest,
  ApiTokenCreateResponse,
  ConnectRequest,
  ConnectedApp,
  SetupStatusResponse,
  RegistrationStatusResponse,
  SystemSetting,
  SystemSettingsResponse,
  UpdateSettingRequest,
  ForgotPasswordRequest,
  ResetPasswordRequest,
  ChangePasswordRequest,
  SMTPStatusResponse,
  UpdateSMTPSettingsRequest,
  StatusPageSettings,
  Widget,
  WidgetTypeMeta,
  WidgetCreateRequest,
  WidgetUpdateRequest,
  TileReorderRequest,
  MetricsResponse,
  TimeRangeOption,
  Snapshot,
  Integration,
  IntegrationKindMeta,
  IntegrationRequest,
  IntegrationTestResult,
  ConvertResult,
  DashboardDocument,
  ImportFormat,
  ImportMode,
  ImportSummary,
  DiscoveryResponse,
  DiscoveryAddRequest,
} from '@/types'
import { getApiUrl as getClientApiUrl } from '@/lib/utils/api-url'
import { bindApiCacheTo, clearApiCache } from '@/lib/pwa'
import { loginUrl } from '@/lib/return-path'

const getApiUrl = (): string | undefined => {
  const defaultPort = '8080'

  // Server-side: use internal Docker network (faster)
  if (typeof window === 'undefined') {
    return (
      process.env.INTERNAL_API_URL ||
      process.env.NEXT_PUBLIC_API_URL ||
      `http://localhost:${defaultPort}/api/v1`
    )
  }

  // Client-side: use shared utility
  return getClientApiUrl()
}

/**
 * ApiClient - Secure API client using httpOnly cookies
 *
 * SECURITY NOTE: This client uses httpOnly cookies for authentication instead of
 * storing JWT tokens in localStorage/sessionStorage, which protects against XSS attacks.
 *
 * - All requests include credentials: 'include' to send httpOnly cookies
 * - Backend sets auth_token cookie with httpOnly, secure, and sameSite flags
 * - No token management in JavaScript - cookies are handled automatically by browser
 */
class ApiClient {
  private async request<T>(endpoint: string, options: RequestInit = {}): Promise<ApiResponse<T>> {
    // Validate API URL at request time (not import time)
    const apiUrl = getApiUrl()
    if (!apiUrl) {
      const errorMsg =
        'API URL not configured. Please set NEXT_PUBLIC_API_URL environment variable.'
      console.error('[API Client]', errorMsg)
      return {
        error: {
          message: errorMsg,
        },
      }
    }

    // A multipart body sets its own content type with the boundary
    const headers: Record<string, string> = {
      ...(options.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }),
      ...(options.headers as Record<string, string>),
    }

    try {
      const response = await fetch(`${apiUrl}${endpoint}`, {
        ...options,
        headers,
        credentials: 'include', // Always send httpOnly cookies with requests
      })

      // Handle 204 No Content responses (empty body)
      if (response.status === 204) {
        return { data: undefined as T }
      }

      // The proxy or server refuses a too large upload before Nimbus sees it
      if (response.status === 413) {
        return { error: { message: 'The file is too large' } }
      }

      // The session is gone, so is the right to its offline copy. Before the
      // body is read: an empty or HTML 401 must clear it too.
      if (response.status === 401 && typeof window !== 'undefined') await clearApiCache()

      // Parse response as text first to handle non-JSON responses gracefully
      const text = await response.text()

      // Handle empty successful responses
      if (!text && response.ok) {
        return { data: undefined as T }
      }

      let data
      try {
        data = JSON.parse(text)
      } catch {
        // Check for common HTML error responses (reverse proxy errors, 404 pages, etc.)
        if (text.includes('<!DOCTYPE') || text.includes('<html')) {
          console.error('[API Client] Received HTML instead of JSON. API URL may be misconfigured.')
          return {
            error: {
              message:
                'Cannot reach API server. If using Docker, ensure NEXT_PUBLIC_API_URL is set to your server IP (e.g., http://192.168.1.100:8080), not "http://backend:8080".',
            },
          }
        }
        console.error('[API Client] Invalid JSON response:', text.substring(0, 200))
        return {
          error: {
            message: 'API returned an invalid response. Check server logs for details.',
          },
        }
      }

      if (!response.ok) {
        // Handle 401 Unauthorized - token is invalid or user doesn't exist
        if (response.status === 401 && typeof window !== 'undefined') {
          // Don't redirect for preferences endpoint - it's okay if user isn't logged in yet
          const isPreferencesEndpoint = endpoint.includes('/users/me/preferences')

          // Redirect to login unless already on login/register page or accessing preferences
          if (
            !isPreferencesEndpoint &&
            !window.location.pathname.startsWith('/login') &&
            !window.location.pathname.startsWith('/register')
          ) {
            window.location.href = loginUrl(window.location.pathname + window.location.search)
          }
        }

        return {
          error: {
            // Backend returns {error: "message"} or {message: "message"}
            message: data.error || data.message || 'An error occurred',
            code: data.code,
            details: data.details,
            fields: data.fields,
          },
        }
      }

      return { data }
    } catch (error) {
      return {
        error: {
          message: error instanceof Error ? error.message : 'Network error',
        },
      }
    }
  }

  // ============================================
  // Authentication
  // ============================================

  async login(credentials: LoginRequest): Promise<ApiResponse<AuthResponse>> {
    // Backend will set httpOnly cookie in response
    // No need to store token - it's handled automatically
    return this.request<AuthResponse>('/auth/login', {
      method: 'POST',
      body: JSON.stringify(credentials),
    })
  }

  async register(data: RegisterRequest): Promise<ApiResponse<AuthResponse>> {
    // Backend will set httpOnly cookie in response
    // No need to store token - it's handled automatically
    return this.request<AuthResponse>('/auth/register', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async logout(): Promise<void> {
    // Call backend to clear httpOnly cookie
    await this.request('/auth/logout', { method: 'POST' })
    // Don't leave this user's dashboard on a shared device
    await clearApiCache()
  }

  async getCurrentUser(): Promise<ApiResponse<User>> {
    const response = await this.request<User>('/auth/me')
    // The offline copy belongs to this user only
    if (response.data?.id) await bindApiCacheTo(response.data.id)
    return response
  }

  async forgotPassword(data: ForgotPasswordRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/auth/forgot-password', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async resetPassword(data: ResetPasswordRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/auth/reset-password', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async changePassword(data: ChangePasswordRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/auth/change-password', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteAccount(): Promise<ApiResponse<{ message: string }>> {
    const response = await this.request<{ message: string }>('/auth/me', {
      method: 'DELETE',
    })
    if (!response.error) await clearApiCache()
    return response
  }

  async uploadAvatar(formData: FormData): Promise<ApiResponse<User>> {
    const response = await this.request<{ user: User }>('/users/me/avatar', {
      method: 'PUT',
      body: formData,
    })
    return response.data ? { data: response.data.user } : { error: response.error }
  }

  // Makes the image the user's background; answers with the new preferences
  async uploadWallpaper(file: File): Promise<ApiResponse<UserPreferences>> {
    const formData = new FormData()
    formData.append('wallpaper', file)
    return this.request<UserPreferences>('/users/me/wallpaper', { method: 'PUT', body: formData })
  }

  // ============================================
  // Services
  // ============================================

  // Board endpoints. Lists take an optional board ID; without one they are
  // about the user's default board, as before boards existed.
  private boardQuery(boardId?: string): string {
    return boardId ? `?board=${encodeURIComponent(boardId)}` : ''
  }

  // The user's boards, then the boards shared with everyone
  async getBoards(): Promise<ApiResponse<Board[]>> {
    return this.request<Board[]>('/boards')
  }

  async createBoard(data: BoardRequest): Promise<ApiResponse<Board>> {
    return this.request<Board>('/boards', { method: 'POST', body: JSON.stringify(data) })
  }

  async updateBoard(id: string, data: BoardRequest): Promise<ApiResponse<Board>> {
    return this.request<Board>(`/boards/${id}`, { method: 'PUT', body: JSON.stringify(data) })
  }

  // ids: the user's own boards in their new order
  async reorderBoards(ids: string[]): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/boards/reorder', {
      method: 'PUT',
      body: JSON.stringify({ boards: ids }),
    })
  }

  // With moveTo the board's tiles and groups go to that board, otherwise
  // they are deleted with it
  async deleteBoard(id: string, moveTo?: string): Promise<ApiResponse<void>> {
    const query = moveTo ? `?move_to=${encodeURIComponent(moveTo)}` : ''
    return this.request<void>(`/boards/${id}${query}`, { method: 'DELETE' })
  }

  // The kinds of the integrations a board's service tiles show
  async getBoardIntegrations(id: string): Promise<ApiResponse<BoardIntegration[]>> {
    return this.request<BoardIntegration[]>(`/boards/${id}/integrations`)
  }

  async getServices(boardId?: string): Promise<ApiResponse<Service[]>> {
    return this.request<Service[]>(`/services${this.boardQuery(boardId)}`)
  }

  async getService(id: string): Promise<ApiResponse<Service>> {
    return this.request<Service>(`/services/${id}`)
  }

  async createService(data: ServiceCreateRequest): Promise<ApiResponse<Service>> {
    return this.request<Service>('/services', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async updateService(id: string, data: ServiceUpdateRequest): Promise<ApiResponse<Service>> {
    return this.request<Service>(`/services/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteService(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/services/${id}`, {
      method: 'DELETE',
    })
  }

  async reorderServices(data: ServiceReorderRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/services/reorder', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async fetchServiceFavicon(params: {
    name?: string
    url?: string
  }): Promise<ApiResponse<{ icon_image_path: string; message: string }>> {
    const qs = new URLSearchParams()
    if (params.name && params.name.trim()) qs.set('name', params.name.trim())
    if (params.url && params.url.trim()) qs.set('url', params.url.trim())
    return this.request<{ icon_image_path: string; message: string }>(
      `/services/favicon?${qs.toString()}`
    )
  }

  async uploadServiceIcon(
    file: File
  ): Promise<ApiResponse<{ icon_image_path: string; message: string }>> {
    const formData = new FormData()
    formData.append('icon', file)
    return this.request('/uploads/service-icon', { method: 'POST', body: formData })
  }

  // ============================================
  // Groups
  // ============================================

  async getGroups(boardId?: string): Promise<ApiResponse<Group[]>> {
    return this.request<Group[]>(`/groups${this.boardQuery(boardId)}`)
  }

  async getGroup(id: string): Promise<ApiResponse<Group>> {
    return this.request<Group>(`/groups/${id}`)
  }

  async createGroup(data: GroupCreateRequest): Promise<ApiResponse<Group>> {
    return this.request<Group>('/groups', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async updateGroup(id: string, data: GroupUpdateRequest): Promise<ApiResponse<Group>> {
    return this.request<Group>(`/groups/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteGroup(
    id: string,
    deleteServices: boolean = false
  ): Promise<ApiResponse<{ message: string }>> {
    const query = deleteServices ? '?delete_services=true' : ''
    return this.request<{ message: string }>(`/groups/${id}${query}`, {
      method: 'DELETE',
    })
  }

  async reorderGroups(data: GroupReorderRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/groups/reorder', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  // ============================================
  // Widgets and dashboard order
  // ============================================

  async getWidgetTypes(): Promise<ApiResponse<WidgetTypeMeta[]>> {
    return this.request<WidgetTypeMeta[]>('/widgets/types')
  }

  async getWidgets(boardId?: string): Promise<ApiResponse<Widget[]>> {
    return this.request<Widget[]>(`/widgets${this.boardQuery(boardId)}`)
  }

  async createWidget(data: WidgetCreateRequest): Promise<ApiResponse<Widget>> {
    return this.request<Widget>('/widgets', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async updateWidget(id: string, data: WidgetUpdateRequest): Promise<ApiResponse<Widget>> {
    return this.request<Widget>(`/widgets/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteWidget(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/widgets/${id}`, {
      method: 'DELETE',
    })
  }

  // ============================================
  // Docker discovery (admins only)
  // ============================================

  // refresh asks Docker again instead of reusing the server's recent answer
  async getDockerDiscovery(refresh = false): Promise<ApiResponse<DiscoveryResponse>> {
    return this.request<DiscoveryResponse>(`/discovery/docker${refresh ? '?refresh=true' : ''}`)
  }

  async addDiscovered(data: DiscoveryAddRequest): Promise<ApiResponse<Service>> {
    return this.request<Service>('/discovery/docker/services', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async ignoreDiscovered(key: string): Promise<ApiResponse<void>> {
    return this.request<void>('/discovery/docker/ignored', {
      method: 'POST',
      body: JSON.stringify({ key }),
    })
  }

  async unignoreDiscovered(key: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/discovery/docker/ignored?key=${encodeURIComponent(key)}`, {
      method: 'DELETE',
    })
  }

  // ============================================
  // Integrations
  // ============================================

  async getIntegrationKinds(): Promise<ApiResponse<IntegrationKindMeta[]>> {
    return this.request<IntegrationKindMeta[]>('/integrations/kinds')
  }

  async getIntegrations(): Promise<ApiResponse<Integration[]>> {
    return this.request<Integration[]>('/integrations')
  }

  async createIntegration(data: IntegrationRequest): Promise<ApiResponse<Integration>> {
    return this.request<Integration>('/integrations', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async updateIntegration(id: string, data: IntegrationRequest): Promise<ApiResponse<Integration>> {
    return this.request<Integration>(`/integrations/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteIntegration(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/integrations/${id}`, { method: 'DELETE' })
  }

  // Tests a connection from the form without saving it
  async testIntegration(data: IntegrationRequest): Promise<ApiResponse<IntegrationTestResult>> {
    return this.request<IntegrationTestResult>('/integrations/test', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  // Tests a saved integration and records the result
  async testSavedIntegration(id: string): Promise<ApiResponse<IntegrationTestResult>> {
    return this.request<IntegrationTestResult>(`/integrations/${id}/test`, { method: 'POST' })
  }

  // Fetches a widget's data now; 429 when it was fetched moments ago
  async refreshWidget(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/widgets/${id}/refresh`, { method: 'POST' })
  }

  // Latest data of all polled widgets, before the stream takes over
  async getDashboardData(boardId?: string): Promise<ApiResponse<Snapshot[]>> {
    return this.request<Snapshot[]>(`/dashboard/data${this.boardQuery(boardId)}`)
  }

  // Saves the order of services and widgets together
  async reorderTiles(data: TileReorderRequest): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/dashboard/reorder', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  // Uptime and response times of a service; interval is the width of a
  // data point in minutes
  async getServiceMetrics(
    id: string,
    range: TimeRangeOption = '24h',
    interval = 5
  ): Promise<ApiResponse<MetricsResponse>> {
    return this.request<MetricsResponse>(`/metrics/${id}?range=${range}&interval=${interval}`)
  }

  // ============================================
  // Health Checks
  // ============================================

  async getServiceHealth(id: string): Promise<ApiResponse<HealthCheck>> {
    return this.request<HealthCheck>(`/health/services/${id}`)
  }

  async getAllServicesHealth(): Promise<ApiResponse<HealthCheck[]>> {
    return this.request<HealthCheck[]>('/health/services')
  }

  // ============================================
  // User Preferences
  // ============================================

  async getPreferences(): Promise<ApiResponse<UserPreferences>> {
    return this.request<UserPreferences>('/users/me/preferences')
  }

  async updatePreferences(data: PreferencesUpdateRequest): Promise<ApiResponse<UserPreferences>> {
    return this.request<UserPreferences>('/users/me/preferences', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  // ============================================
  // Dashboard export/import
  // ============================================

  async exportDashboard(): Promise<ApiResponse<DashboardDocument>> {
    return this.request<DashboardDocument>('/export')
  }

  // document is the file's text as is; the server validates it. A dry run
  // changes nothing and tells what the import would do.
  // With matchGroups a merge puts tiles into the user's group of the same
  // name instead of adding a second one.
  async importDashboard(
    document: string,
    mode: ImportMode,
    dryRun = false,
    matchGroups = false
  ): Promise<ApiResponse<ImportSummary>> {
    const query = new URLSearchParams({
      mode,
      ...(dryRun ? { dry_run: '1' } : {}),
      ...(matchGroups ? { match_groups: '1' } : {}),
    })
    return this.request<ImportSummary>(`/import?${query}`, { method: 'POST', body: document })
  }

  // Turns the config of another dashboard into a document to import; nothing
  // is changed. host is where docker-compose ports are reached.
  async convertConfig(
    config: string,
    format: ImportFormat | 'auto',
    host: string
  ): Promise<ApiResponse<ConvertResult>> {
    const query = new URLSearchParams({ format, host })
    return this.request<ConvertResult>(`/import/convert?${query}`, {
      method: 'POST',
      body: config,
      headers: { 'Content-Type': 'text/plain' },
    })
  }

  // ============================================
  // What AI assistants changed
  // ============================================

  async getAssistantChanges(): Promise<ApiResponse<AssistantChange[]>> {
    return this.request<AssistantChange[]>('/dashboard/changes')
  }

  // Undoes a change, or does it again. When that would overwrite newer edits
  // nothing happens and error.details holds the conflicts; force overwrites.
  async revertAssistantChange(
    id: string,
    action: 'undo' | 'redo',
    force = false
  ): Promise<ApiResponse<AssistantChange>> {
    return this.request<AssistantChange>(`/dashboard/changes/${id}/${action}`, {
      method: 'POST',
      body: JSON.stringify({ force }),
    })
  }

  // ============================================
  // Admin User Management
  // ============================================

  async getAllUsers(params?: UserFilterParams): Promise<ApiResponse<PaginatedUsersResponse>> {
    const query = new URLSearchParams()

    if (params?.search) query.append('search', params.search)
    if (params?.role) query.append('role', params.role)
    if (params?.page) query.append('page', params.page.toString())
    if (params?.limit) query.append('limit', params.limit.toString())

    const queryString = query.toString()
    const url = queryString ? `/admin/users?${queryString}` : '/admin/users'

    return this.request<PaginatedUsersResponse>(url)
  }

  async getUserStats(): Promise<ApiResponse<{ total: number; admins: number; users: number }>> {
    return this.request<{ total: number; admins: number; users: number }>('/admin/users/stats')
  }

  async updateUserRole(userId: string, role: 'admin' | 'user'): Promise<ApiResponse<User>> {
    return this.request<User>(`/admin/users/${userId}/role`, {
      method: 'PUT',
      body: JSON.stringify({ role }),
    })
  }

  async deleteUser(userId: string): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>(`/admin/users/${userId}`, {
      method: 'DELETE',
    })
  }

  // OAuth methods
  /**
   * Get OAuth provider status (which providers are configured)
   */
  async getOAuthProviders(): Promise<ApiResponse<{ providers: OAuthProviderStatus[] }>> {
    return this.request<{ providers: OAuthProviderStatus[] }>('/auth/oauth/providers')
  }

  /**
   * Initiate OAuth login flow - redirects to provider
   */
  initiateOAuth(provider: OAuthProvider, redirectTo?: string, rememberMe?: boolean): void {
    const apiUrl = getApiUrl()
    if (!apiUrl) {
      console.error('API URL not configured for OAuth')
      return
    }

    const params = new URLSearchParams()
    if (redirectTo) params.set('redirect', redirectTo)
    if (rememberMe) params.set('remember_me', 'true')
    const queryString = params.toString()
    window.location.href = `${apiUrl}/auth/oauth/${provider}${queryString ? '?' + queryString : ''}`
  }

  /**
   * Start connecting an OAuth provider to the current user's account.
   * Returns the provider URL to send the browser to.
   */
  async linkOAuthProvider(provider: OAuthProvider): Promise<ApiResponse<{ url: string }>> {
    return this.request<{ url: string }>(`/auth/oauth/link/${provider}`, { method: 'POST' })
  }

  /**
   * Unlink an OAuth provider from the current user's account
   */
  async unlinkOAuthProvider(
    provider: OAuthProvider
  ): Promise<ApiResponse<{ message: string; user: User }>> {
    return this.request<{ message: string; user: User }>(`/auth/oauth/unlink/${provider}`, {
      method: 'DELETE',
    })
  }

  // ============================================
  // Webhooks
  // ============================================

  async getWebhooks(): Promise<ApiResponse<Webhook[]>> {
    return this.request<Webhook[]>('/webhooks')
  }

  async getWebhook(id: string): Promise<ApiResponse<Webhook>> {
    return this.request<Webhook>(`/webhooks/${id}`)
  }

  async createWebhook(data: WebhookCreateRequest): Promise<ApiResponse<Webhook>> {
    return this.request<Webhook>('/webhooks', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async updateWebhook(id: string, data: WebhookUpdateRequest): Promise<ApiResponse<Webhook>> {
    return this.request<Webhook>(`/webhooks/${id}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async deleteWebhook(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/webhooks/${id}`, {
      method: 'DELETE',
    })
  }

  async testWebhook(id: string): Promise<ApiResponse<WebhookTestResult>> {
    return this.request<WebhookTestResult>(`/webhooks/${id}/test`, {
      method: 'POST',
    })
  }

  async getWebhookLogs(id: string, limit?: number): Promise<ApiResponse<WebhookLog[]>> {
    const query = limit ? `?limit=${limit}` : ''
    return this.request<WebhookLog[]>(`/webhooks/${id}/logs${query}`)
  }

  // ============================================
  // API Tokens (personal access tokens)
  // ============================================

  async getApiTokens(): Promise<ApiResponse<ApiToken[]>> {
    return this.request<ApiToken[]>('/tokens')
  }

  async createApiToken(data: ApiTokenCreateRequest): Promise<ApiResponse<ApiTokenCreateResponse>> {
    return this.request<ApiTokenCreateResponse>('/tokens', {
      method: 'POST',
      body: JSON.stringify(data),
    })
  }

  async deleteApiToken(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/tokens/${id}`, {
      method: 'DELETE',
    })
  }

  // ============================================
  // AI apps that sign in to /mcp
  // ============================================

  // query is that of the consent page, "?" included: the app's own request
  async getConnectRequest(query: string): Promise<ApiResponse<ConnectRequest>> {
    return this.request<ConnectRequest>(`/oauth/authorize${query}`)
  }

  async answerConnectRequest(
    query: string,
    answer: { approve: boolean; write: boolean }
  ): Promise<ApiResponse<{ redirect_to: string }>> {
    return this.request<{ redirect_to: string }>(`/oauth/authorize${query}`, {
      method: 'POST',
      body: JSON.stringify(answer),
    })
  }

  async getConnectedApps(): Promise<ApiResponse<ConnectedApp[]>> {
    return this.request<ConnectedApp[]>('/oauth/connections')
  }

  async disconnectApp(id: string): Promise<ApiResponse<void>> {
    return this.request<void>(`/oauth/connections/${id}`, {
      method: 'DELETE',
    })
  }

  // ============================================
  // Setup (First-time installation)
  // ============================================

  async getSetupStatus(): Promise<ApiResponse<SetupStatusResponse>> {
    return this.request<SetupStatusResponse>('/setup/status')
  }

  async getRegistrationStatus(): Promise<ApiResponse<RegistrationStatusResponse>> {
    return this.request<RegistrationStatusResponse>('/setup/registration-status')
  }

  async createInitialAdmin(data: RegisterRequest): Promise<ApiResponse<AuthResponse>> {
    const response = await this.request<AuthResponse>('/setup/admin', {
      method: 'POST',
      body: JSON.stringify(data),
    })
    if (!response.error) await clearApiCache()
    return response
  }

  // ============================================
  // System Settings (Admin only)
  // ============================================

  async getSystemSettings(): Promise<ApiResponse<SystemSettingsResponse>> {
    return this.request<SystemSettingsResponse>('/admin/settings')
  }

  async getSystemSetting(key: string): Promise<ApiResponse<SystemSetting>> {
    return this.request<SystemSetting>(`/admin/settings/${key}`)
  }

  async updateSystemSetting(
    key: string,
    data: UpdateSettingRequest
  ): Promise<ApiResponse<SystemSetting>> {
    return this.request<SystemSetting>(`/admin/settings/${key}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async updateSMTPSettings(
    data: UpdateSMTPSettingsRequest
  ): Promise<ApiResponse<{ message: string }>> {
    return this.request<{ message: string }>('/admin/settings/smtp', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async getStatusPageSettings(): Promise<ApiResponse<StatusPageSettings>> {
    return this.request<StatusPageSettings>('/admin/status-page')
  }

  async updateStatusPageSettings(
    data: StatusPageSettings
  ): Promise<ApiResponse<StatusPageSettings>> {
    return this.request<StatusPageSettings>('/admin/status-page', {
      method: 'PUT',
      body: JSON.stringify(data),
    })
  }

  async getSMTPStatus(): Promise<ApiResponse<SMTPStatusResponse>> {
    return this.request<SMTPStatusResponse>('/admin/settings/smtp/status')
  }

  async testSMTPConnection(
    data?: UpdateSMTPSettingsRequest
  ): Promise<ApiResponse<{ success: boolean; message: string }>> {
    return this.request<{ success: boolean; message: string }>('/admin/settings/smtp/test', {
      method: 'POST',
      body: data ? JSON.stringify(data) : undefined,
    })
  }
}

// Export singleton instance
export const api = new ApiClient()
