import { describe, expect, it } from 'vitest'
import {
  ACCOUNT_COLORS,
  NO_ACCOUNTS,
  accountOf,
  accountUse,
  assignAccount,
  newAccountId,
  parseAccounts,
  pruneAccounts,
  validEmail,
  withAccounts,
  type LoginAccounts,
} from '@/lib/login-accounts'

const games = { id: 'a1', name: 'Juegos', email: 'juegos@example.com', color: '#22c55e' }
const dev = { id: 'a2', name: 'Developer', email: 'dev@example.com', color: '#0ea5e9' }
const doc: LoginAccounts = {
  v: 1,
  accounts: [games, dev],
  services: { steam: 'a1', epic: 'a1', github: 'a2' },
}

describe('the accounts the user signs in with', () => {
  it('reads what the server stores as it is', () => {
    expect(parseAccounts(JSON.parse(JSON.stringify(doc)))).toEqual(doc)
  })

  it('reads nothing from what is not a document of them', () => {
    for (const stored of [undefined, null, {}, [], 'x', { v: 2, accounts: [] }, { v: 1 }]) {
      expect(parseAccounts(stored), JSON.stringify(stored)).toEqual(NO_ACCOUNTS)
    }
  })

  it('leaves out what is not an account, and a service whose account is not there', () => {
    const read = parseAccounts({
      v: 1,
      accounts: [
        games,
        null,
        'x',
        { id: 'a1', name: 'Twice', email: 'twice@example.com' },
        { id: '', email: 'noid@example.com' },
        { id: 'a3', name: 'No email' },
        { id: 'a4', email: ' aux@example.com ', color: 'pink', password: 'never kept' },
      ],
      services: { steam: 'a1', gone: 'a9', odd: 7, twitch: 'a4' },
    })
    expect(read.accounts).toEqual([
      games,
      // Without a label the email is the label; a color that is not one gets a default
      { id: 'a4', name: 'aux@example.com', email: 'aux@example.com', color: ACCOUNT_COLORS[1] },
    ])
    expect(read.services).toEqual({ steam: 'a1', twitch: 'a4' })
    expect(JSON.stringify(read)).not.toContain('never kept')
  })

  it('knows the account of a service', () => {
    expect(accountOf(doc, 'steam')).toEqual(games)
    expect(accountOf(doc, 'github')).toEqual(dev)
    expect(accountOf(doc, 'plex')).toBeUndefined()
    expect(accountUse(doc)).toEqual({ a1: 2, a2: 1 })
  })

  it('gives a new account an ID nobody has', () => {
    expect(newAccountId([])).toBe('a1')
    expect(newAccountId([games, dev])).toBe('a3')
    expect(newAccountId([games, { ...dev, id: 'a3' }])).toBe('a4')
  })

  it('leaves the services of a removed account with none', () => {
    const next = withAccounts(doc, [{ ...games, name: 'Gaming' }])
    expect(next.accounts).toEqual([{ ...games, name: 'Gaming' }])
    expect(next.services).toEqual({ steam: 'a1', epic: 'a1' })
  })

  it('gives services an account, and takes it off them', () => {
    expect(assignAccount(doc, ['github', 'plex'], 'a1').services).toEqual({
      steam: 'a1',
      epic: 'a1',
      github: 'a1',
      plex: 'a1',
    })
    expect(assignAccount(doc, ['steam', 'plex'], '').services).toEqual({ epic: 'a1', github: 'a2' })
    // An account that is not in the list changes nothing
    expect(assignAccount(doc, ['steam'], 'a9')).toBe(doc)
    expect(doc.services.steam).toBe('a1')
  })

  it('forgets the services that no longer exist', () => {
    expect(pruneAccounts(doc, ['steam', 'github', 'other']).services).toEqual({
      steam: 'a1',
      github: 'a2',
    })
    expect(pruneAccounts(doc, ['steam', 'epic', 'github'])).toBe(doc)
  })

  it('tells an email from a slip', () => {
    for (const email of ['a@b.co', 'juegos+steam@example.com']) expect(validEmail(email)).toBe(true)
    for (const email of ['', 'juegos', 'juegos@', '@example.com', 'a b@example.com', 'a@b']) {
      expect(validEmail(email), email).toBe(false)
    }
    expect(validEmail(`${'a'.repeat(250)}@b.co`)).toBe(false)
  })
})
