import { NextResponse } from 'next/server'
import type { NextRequest } from 'next/server'
import { jwtVerify } from 'jose'
import { fetchPublicStatus } from '@/lib/status-page'
import { PUBLIC_PAGE_HEADER } from '@/i18n/locale'
import { loginUrl } from '@/lib/return-path'

/**
 * Next.js Proxy for Server-Side Authentication
 *
 * This proxy runs before any page renders, providing:
 * - Fast JWT validation without backend calls (improves performance)
 * - Protection against SSR/hydration mismatches
 * - Proper redirects before page load
 * - Automatic cleanup of invalid/expired tokens
 *
 * Performance: Validates JWT tokens locally by checking signature and expiration
 * instead of making backend API calls on every request.
 */

// Define public routes that don't require authentication
const publicPaths = ['/login', '/register']

// Landing page mode: show marketing page at "/" for demo instances
const SHOW_LANDING_PAGE = process.env.SHOW_LANDING_PAGE === 'true'

// Define protected routes that require authentication
const protectedPaths = [
  '/dashboard',
  '/board',
  '/services',
  '/settings',
  '/admin',
  '/oauth/authorize',
]

// fail-fast validation
const JWT_SECRET = process.env.JWT_SECRET
if (!JWT_SECRET) {
  throw new Error('JWT_SECRET must be set in environment variables')
}
if (JWT_SECRET.length < 32) {
  throw new Error('JWT_SECRET must be at least 32 characters for security')
}

// Cache the encoded secret to avoid encoding on every validation
const ENCODED_SECRET = new TextEncoder().encode(JWT_SECRET)

// JWT verification options for security
const JWT_VERIFY_OPTIONS = {
  algorithms: ['HS256'], // Only allow HS256 to prevent algorithm confusion attacks
}

/**
 * Validates JWT token locally without calling backend API
 * Much faster and reduces backend load
 *
 * Security features:
 * - Algorithm whitelist (HS256 only)
 * - Signature verification
 * - Expiration checking
 */
async function validateToken(token: string): Promise<boolean> {
  try {
    await jwtVerify(token, ENCODED_SECRET, JWT_VERIFY_OPTIONS)
    return true
  } catch (error) {
    // Log validation failure for observability (don't log token for security)
    console.warn(
      '[Proxy] Token validation failed:',
      error instanceof Error ? error.message : 'Unknown error'
    )
    return false
  }
}

// Lets the request through. Only /status gets PUBLIC_PAGE_HEADER, and only
// from here: a client sending it would otherwise pin any page to English.
function next(request: NextRequest, publicPage = false) {
  const headers = new Headers(request.headers)
  if (publicPage) headers.set(PUBLIC_PAGE_HEADER, '1')
  else headers.delete(PUBLIC_PAGE_HEADER)
  return NextResponse.next({ request: { headers } })
}

export default async function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl

  // While the public status page is off it must look like any address that
  // does not exist. notFound() in the page itself answers with other headers
  // and markup than an unknown route, so send it to one ("/-" is no page).
  // The bundled nginx hides the header this rewrite adds.
  if (pathname === '/status') {
    const status = await fetchPublicStatus(request.headers)
    if (status.state === 'disabled') {
      return NextResponse.rewrite(new URL('/-', request.url))
    }
    // Not the visitor's page: i18n/request.ts gives it no user language
    return next(request, true)
  }

  // Get auth token from httpOnly cookie
  const authToken = request.cookies.get('auth_token')?.value

  // Check if current path is protected
  const isProtectedPath = protectedPaths.some((path) => pathname.startsWith(path))
  const isPublicPath = publicPaths.some((path) => pathname.startsWith(path))

  // If accessing a protected path, validate the token
  if (isProtectedPath) {
    const login = new URL(loginUrl(pathname + request.nextUrl.search), request.url)
    if (!authToken) {
      // No token at all - redirect to login
      return NextResponse.redirect(login)
    }

    // Validate token locally (fast, no backend call)
    const isValid = await validateToken(authToken)
    if (!isValid) {
      // Token is invalid or expired - clear cookie and redirect to login
      const redirectResponse = NextResponse.redirect(login)
      // Clear the invalid cookie
      redirectResponse.cookies.set('auth_token', '', {
        maxAge: 0,
        path: '/',
      })
      return redirectResponse
    }
  }

  // If accessing public auth pages (login/register) with token, clear invalid ones
  if (isPublicPath && authToken) {
    // Validate token signature - if invalid, clear it
    const isValid = await validateToken(authToken)
    if (!isValid) {
      // Clear invalid cookie
      const response = next(request)
      response.cookies.set('auth_token', '', { maxAge: 0, path: '/' })
      return response
    }
  }

  // If accessing root path, redirect based on authentication and landing page mode
  if (pathname === '/') {
    if (authToken) {
      // Validate token signature before redirecting
      const isValid = await validateToken(authToken)
      if (isValid) {
        // Authenticated users always go to dashboard
        // Keeps the query, so /?safe=1 still opens without custom CSS
        return NextResponse.redirect(new URL('/dashboard' + request.nextUrl.search, request.url))
      }
      // Token is invalid/expired - clear it and continue to unauthenticated flow
      if (SHOW_LANDING_PAGE) {
        const response = next(request)
        response.cookies.set('auth_token', '', { maxAge: 0, path: '/' })
        return response
      }
      // Self-hosted mode: redirect to login with cleared cookie
      const redirectResponse = NextResponse.redirect(new URL('/login', request.url))
      redirectResponse.cookies.set('auth_token', '', { maxAge: 0, path: '/' })
      return redirectResponse
    }
    // No token - unauthenticated user at root
    if (SHOW_LANDING_PAGE) {
      // Demo mode: show the marketing landing page
      return next(request)
    }
    // Self-hosted mode: redirect to login
    return NextResponse.redirect(new URL('/login', request.url))
  }

  // Allow the request to continue
  return next(request)
}

// Configure which paths the proxy should run on
export const config = {
  matcher: [
    /*
     * Match all request paths except:
     * - _next/static (static files)
     * - _next/image (image optimization files)
     * - favicon.ico (favicon file)
     * - public folder files
     */
    '/((?!_next/static|_next/image|favicon.ico|.*\\.(?:svg|png|jpg|jpeg|gif|webp)$).*)',
  ],
}
