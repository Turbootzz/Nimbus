import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { bindPagesTo, forgetPages, pageMemory, useRemembered } from '@/lib/page-memory'

const NONE: string[] = []
const open = (key = 'page') => renderHook(() => useRemembered(key, NONE))

describe('page memory', () => {
  it('starts a page with what it showed last', () => {
    const first = open()
    expect(first.result.current).toMatchObject([NONE, {}, false])
    act(() => first.result.current[1](['a']))
    first.unmount()

    expect(open().result.current).toMatchObject([['a'], {}, true])
    expect(open('other').result.current[2]).toBe(false)
  })

  it('does not take a load that failed for an empty page', () => {
    open().unmount()
    expect(open().result.current[2]).toBe(false)
  })

  it('remembers an answer that is empty', () => {
    const first = open()
    act(() => first.result.current[1]([]))
    expect(open().result.current[2]).toBe(true)
  })

  it('remembers a choice that went back to the first one', () => {
    const first = open()
    act(() => first.result.current[1](['a']))
    act(() => first.result.current[1](NONE))
    first.unmount()
    expect(open().result.current).toMatchObject([NONE, {}, true])
  })

  it('leaves what was stored before its first effect', () => {
    renderHook(() => {
      const page = useRemembered('page', NONE)
      if (!pageMemory().has('page')) pageMemory().set('page', ['preloaded'])
      return page
    })
    expect(pageMemory().get('page')).toEqual(['preloaded'])
  })

  it('forgets everything when the session ends, also what an open page still gets', () => {
    const old = open()
    act(() => old.result.current[1](['a']))
    forgetPages()
    act(() => old.result.current[1](['late']))
    expect(open().result.current[2]).toBe(false)
  })

  it('keeps nothing of one user for the next', () => {
    bindPagesTo('ann')
    pageMemory().set('page', ['a'])
    bindPagesTo('ann')
    expect(pageMemory().has('page')).toBe(true)
    bindPagesTo('ben')
    expect(pageMemory().has('page')).toBe(false)
  })
})
