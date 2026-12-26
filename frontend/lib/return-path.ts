// The page where a user lets an app connect to /mcp, with the app's request in
// its query string. The backend sends browsers here (internal/oauthserver).
const CONSENT_PAGE = '/oauth/authorize?'

/**
 * Where to go after signing in. The path comes from the address bar, so it may
 * only be the consent page: anything else, such as a link to another site,
 * becomes the dashboard. OAuthHandler.returnPath in the backend does the same.
 */
export function returnPath(next: string | null | undefined): string {
  return next?.startsWith(CONSENT_PAGE) ? next : '/dashboard'
}

/** The login page, which brings a user who has to sign in first back to `path` */
export function loginUrl(path: string): string {
  return path.startsWith(CONSENT_PAGE) ? `/login?next=${encodeURIComponent(path)}` : '/login'
}
