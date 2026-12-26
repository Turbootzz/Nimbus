import type { NextConfig } from 'next'
import createNextIntlPlugin from 'next-intl/plugin'

// The service worker must be revalidated on every load, or a deploy would not
// reach installed apps
const workerHeaders = [
  { key: 'Content-Type', value: 'application/javascript; charset=utf-8' },
  { key: 'Cache-Control', value: 'no-cache, no-store, must-revalidate' },
]

// Another site must not show the page where a user lets an app in, with
// something else painted over it. The page's address is the app's request.
const consentHeaders = [
  { key: 'X-Frame-Options', value: 'DENY' },
  { key: 'Content-Security-Policy', value: "frame-ancestors 'none'" },
  { key: 'Referrer-Policy', value: 'same-origin' },
]

const nextConfig: NextConfig = {
  env: {
    // Names the service worker's static cache, so each build gets a fresh one
    NEXT_PUBLIC_BUILD_ID: Date.now().toString(36),
  },
  async headers() {
    return [
      { source: '/sw.js', headers: workerHeaders },
      { source: '/sw-routing.js', headers: workerHeaders },
      { source: '/oauth/:path*', headers: consentHeaders },
    ]
  },
  // Don't let `next dev` generate AGENTS.md / CLAUDE.md in the repo: no agent
  // rules, and no upgrade reminders, which write their own block on every
  // start since 16.5. This also turns off the security advisory reminders of
  // `next dev` and `next build`; dependabot covers those.
  agentRules: false,
  experimental: { agentUpgrade: false },
  images: {
    // Allow external images from any domain for user-provided icon URLs
    remotePatterns: [
      {
        protocol: 'https',
        hostname: '**', // Wildcard to allow any HTTPS domain
      },
      {
        protocol: 'http',
        hostname: '**', // Wildcard to allow any HTTP domain (for local development)
      },
    ],
    // Reasonable size limits for icon images
    deviceSizes: [64, 96, 128, 256],
    imageSizes: [16, 32, 48, 64, 96, 128],
  },
}

// Reads the language of each request from i18n/request.ts
export default createNextIntlPlugin()(nextConfig)
