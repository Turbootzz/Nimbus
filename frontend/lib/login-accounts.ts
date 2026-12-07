// Personal fork (docs/PERSONAL.md): the accounts the user signs in to their
// services with. A label, an email and a color each, and which service uses
// which. Never a password: that is what a password manager is for. The
// server keeps them as one document per user and does not look inside.

export interface LoginAccount {
  id: string
  // A short label: Games, Personal
  name: string
  email: string
  color: string
}

export interface LoginAccounts {
  v: 1
  accounts: LoginAccount[]
  // The account of each service that has one: service ID to account ID
  services: Record<string, string>
}

export const NO_ACCOUNTS: LoginAccounts = { v: 1, accounts: [], services: {} }

export const MAX_ACCOUNTS = 50
export const MAX_ACCOUNT_NAME = 40
export const MAX_ACCOUNT_EMAIL = 254
// What a new account is painted with until another color is picked
export const ACCOUNT_COLORS = [
  '#f59e0b',
  '#22c55e',
  '#0ea5e9',
  '#8b5cf6',
  '#ec4899',
  '#64748b',
  '#ef4444',
  '#14b8a6',
]

const text = (value: unknown) => (typeof value === 'string' ? value.trim() : '')

// Something before an @ and something with a dot after it, no spaces: enough
// to catch a slip, not to judge an address
export function validEmail(email: string): boolean {
  return email.length <= MAX_ACCOUNT_EMAIL && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)
}

// parseAccounts reads what the server stores. It never fails: what is not
// an account is left out, and so is a service whose account is not there.
export function parseAccounts(document: unknown): LoginAccounts {
  if (!document || typeof document !== 'object') return NO_ACCOUNTS
  const { v, accounts, services } = document as Record<string, unknown>
  if (v !== 1 || !Array.isArray(accounts)) return NO_ACCOUNTS
  const read: LoginAccount[] = []
  const ids = new Set<string>()
  for (const entry of accounts.slice(0, MAX_ACCOUNTS)) {
    if (!entry || typeof entry !== 'object') continue
    const account = entry as Record<string, unknown>
    const id = text(account.id)
    const email = text(account.email)
    if (!id || ids.has(id) || !email) continue
    ids.add(id)
    const color = text(account.color)
    read.push({
      id,
      name: text(account.name).slice(0, MAX_ACCOUNT_NAME) || email,
      email: email.slice(0, MAX_ACCOUNT_EMAIL),
      color: /^#[0-9a-f]{6}$/i.test(color)
        ? color
        : ACCOUNT_COLORS[read.length % ACCOUNT_COLORS.length],
    })
  }
  const used: Record<string, string> = {}
  if (services && typeof services === 'object' && !Array.isArray(services)) {
    for (const [serviceId, accountId] of Object.entries(services)) {
      if (typeof accountId === 'string' && ids.has(accountId)) used[serviceId] = accountId
    }
  }
  return { v: 1, accounts: read, services: used }
}

// The account a service is signed in to with, if it has one
export function accountOf(doc: LoginAccounts, serviceId: string): LoginAccount | undefined {
  const id = doc.services[serviceId]
  return id ? doc.accounts.find((account) => account.id === id) : undefined
}

// An ID no account of the list has
export function newAccountId(accounts: LoginAccount[]): string {
  const taken = new Set(accounts.map((account) => account.id))
  let n = accounts.length + 1
  while (taken.has(`a${n}`)) n++
  return `a${n}`
}

// The list with other accounts in it. The services of an account that is
// no longer there are left with none.
export function withAccounts(doc: LoginAccounts, accounts: LoginAccount[]): LoginAccounts {
  const ids = new Set(accounts.map((account) => account.id))
  return {
    v: 1,
    accounts,
    services: Object.fromEntries(
      Object.entries(doc.services).filter(([, accountId]) => ids.has(accountId))
    ),
  }
}

// Gives some services an account, or with '' takes it off them
export function assignAccount(
  doc: LoginAccounts,
  serviceIds: string[],
  accountId: string
): LoginAccounts {
  if (accountId && !doc.accounts.some((account) => account.id === accountId)) return doc
  const services = { ...doc.services }
  for (const serviceId of serviceIds) {
    if (accountId) services[serviceId] = accountId
    else delete services[serviceId]
  }
  return { ...doc, services }
}

// Without the services that no longer exist, so the document does not
// grow with what was deleted
export function pruneAccounts(doc: LoginAccounts, serviceIds: Iterable<string>): LoginAccounts {
  const alive = new Set(serviceIds)
  const services = Object.fromEntries(
    Object.entries(doc.services).filter(([serviceId]) => alive.has(serviceId))
  )
  return Object.keys(services).length === Object.keys(doc.services).length
    ? doc
    : { ...doc, services }
}

// How many services use each account
export function accountUse(doc: LoginAccounts): Record<string, number> {
  const use: Record<string, number> = {}
  for (const accountId of Object.values(doc.services)) use[accountId] = (use[accountId] ?? 0) + 1
  return use
}
