import { beforeEach, describe, expect, it, vi } from 'vitest'
import { API_CACHE, bindApiCacheTo, clearApiCache } from '@/lib/pwa'
import { api } from '@/lib/api'
import { getLastBoard, setLastBoard } from '@/lib/boards'
import { pageMemory } from '@/lib/page-memory'

describe('offline cache owner', () => {
  const deleteCache = vi.fn(async () => true)
  const reload = vi.fn()

  beforeEach(() => {
    const store = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => store.set(key, value),
      removeItem: (key: string) => store.delete(key),
    })
    deleteCache.mockClear()
    vi.stubGlobal('caches', { delete: deleteCache })
    reload.mockClear()
    vi.spyOn(window.location, 'reload').mockImplementation(reload)
  })

  it('drops the offline copy when another user turns out to be signed in', async () => {
    await bindApiCacheTo('user-a')
    deleteCache.mockClear()

    await bindApiCacheTo('user-b')

    expect(deleteCache).toHaveBeenCalledWith(API_CACHE)
  })

  it('forgets the board the last user opened', async () => {
    await bindApiCacheTo('user-a')
    setLastBoard('b-lab')
    await clearApiCache() // user B signs in
    expect(getLastBoard()).toBeNull()

    await bindApiCacheTo('user-b')
    setLastBoard('b-lab')
    await bindApiCacheTo('user-c') // a session change no purge saw
    expect(getLastBoard()).toBeNull()
  })

  it('forgets what the pages of the last user showed', async () => {
    await bindApiCacheTo('user-a')
    pageMemory().set('services:', ['a'])
    await bindApiCacheTo('user-a')
    expect(pageMemory().size).toBe(1)
    await clearApiCache() // user B signs in
    expect(pageMemory().size).toBe(0)

    await bindApiCacheTo('user-b')
    pageMemory().set('services:', ['b'])
    localStorage.removeItem('offlineCacheOwner') // so only the pages know of B
    await bindApiCacheTo('user-c')
    expect(pageMemory().size).toBe(0)
  })

  it('starts over when another user was signed in behind an open page', async () => {
    await bindApiCacheTo('user-a')
    await bindApiCacheTo('user-a')
    expect(reload).not.toHaveBeenCalled()
    await bindApiCacheTo('user-b') // the cookie was swapped
    expect(reload).toHaveBeenCalledTimes(1)
    localStorage.setItem('offlineCacheOwner', 'user-c') // or another tab signed in
    await bindApiCacheTo('user-c')
    expect(reload).toHaveBeenCalledTimes(2)

    await clearApiCache() // signing in here goes to a new page already
    await bindApiCacheTo('user-d')
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it('knows whose pages it has after a purge', async () => {
    await bindApiCacheTo('user-a')
    await bindApiCacheTo('user-b') // purges the copy of A
    pageMemory().set('services:', ['b'])
    localStorage.setItem('offlineCacheOwner', 'user-c') // C signs in, in another tab
    await bindApiCacheTo('user-c')
    expect(pageMemory().size).toBe(0)
  })

  it('keeps what a new user synced after signing in', async () => {
    await bindApiCacheTo('user-a')
    await clearApiCache() // user B signs in
    deleteCache.mockClear()

    await bindApiCacheTo('user-b')

    expect(deleteCache).not.toHaveBeenCalled()
  })

  it('keeps the offline copy for the same user', async () => {
    await bindApiCacheTo('user-a')
    deleteCache.mockClear()

    await bindApiCacheTo('user-a')

    expect(deleteCache).not.toHaveBeenCalled()
  })
})

describe('a 401 from the API', () => {
  it('drops the offline copy whatever the body, with the usual parse error', async () => {
    const deleteCache = vi.fn(async () => true)
    vi.stubGlobal('caches', { delete: deleteCache })
    const logError = vi.spyOn(console, 'error').mockImplementation(() => {})

    for (const [body, message] of [
      ['', 'invalid response'],
      ['<!DOCTYPE html><html>Unauthorized</html>', 'Cannot reach API server'],
    ]) {
      deleteCache.mockClear()
      vi.stubGlobal(
        'fetch',
        vi.fn(async () => new Response(body, { status: 401 }))
      )

      const result = await api.getCurrentUser()

      expect(result.error?.message).toContain(message)
      expect(deleteCache).toHaveBeenCalledWith(API_CACHE)
    }
    logError.mockRestore()
    vi.unstubAllGlobals()
  })
})
