import { afterEach, describe, expect, it, vi } from 'vitest'
import { iqTestsAPI } from '../iqTests'
import { apiClient } from '@/api/client'

it('sends group_id only for a group-specific IQ release', async () => {
  const post = vi.spyOn(apiClient, 'post').mockResolvedValue({ data: { success: true } })
  try {
    for (const action of ['release', 'hold', 'auto'] as const) {
      await iqTestsAPI.overrideAccount(15, action, 7)
      expect(post).toHaveBeenLastCalledWith('/admin/iq-tests/accounts/15/override',
        action === 'release' ? { action, group_id: 7 } : { action })
    }
    await iqTestsAPI.overrideAccount(15, 'release')
    expect(post).toHaveBeenLastCalledWith('/admin/iq-tests/accounts/15/override', { action: 'release' })
  } finally {
    post.mockRestore()
  }
})

describe('IQ test streams', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    localStorage.clear()
  })

  it('handles split UTF-8 and CRLF frames and returns the saved run', async () => {
    const run = { id: 42, status: 'success', response_text: '鹈鹕' }
    const bytes = new TextEncoder().encode([
      'event: start\r\ndata: {}',
      'event: content\r\ndata: {"text":"鹈鹕"}',
      'event: complete\r\ndata: ' + JSON.stringify({ run }),
      ''
    ].join('\r\n\r\n'))
    const fetch = vi.fn().mockResolvedValue(new Response(new ReadableStream({
      start(controller) {
        for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
        controller.close()
      }
    })))
    vi.stubGlobal('fetch', fetch)
    localStorage.setItem('auth_token', 'test-token')
    const events = vi.fn()
    const result = await iqTestsAPI.runAccount(5, { model_id: 'm', prompt_id: 2 }, events, new AbortController().signal)
    expect(result).toEqual(run)
    expect(events.mock.calls.map(([event]) => event.type)).toEqual(['start', 'content', 'complete'])
    expect(events).toHaveBeenCalledWith({ type: 'content', text: '鹈鹕' })
    expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/admin/iq-tests/run/account'), expect.objectContaining({
      body: '{"model_id":"m","prompt_id":2,"account_id":5}',
      headers: expect.objectContaining({ Authorization: 'Bearer test-token', Accept: 'text/event-stream' })
    }))
  })

  it('retains a failed benchmark when the error event includes its persisted record', async () => {
    const run = { id: 43, status: 'timeout' }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('event: error\ndata: ' + JSON.stringify({ run, message: 'timed out' }) + '\n\n')))
    const result = await iqTestsAPI.runAccount(5, { model_id: 'm', prompt_id: 2 }, vi.fn(), new AbortController().signal)
    expect(result).toEqual(run)
  })

  it('streams group attempts and ignores heartbeat comments', async () => {
    const run = { id: 44, status: 'success', response_text: 'Recovered' }
    const frames = [
      'event: start\ndata: {"run_id":44}',
      ': keepalive',
      'event: retry\ndata: {"run_id":44}',
      'event: thinking\ndata: {"text":"Retry reasoning"}',
      'event: complete\ndata: ' + JSON.stringify({ run }),
      ''
    ].join('\n\n')
    const fetch = vi.fn().mockResolvedValue(new Response(frames))
    vi.stubGlobal('fetch', fetch)
    const events = vi.fn()
    const signal = new AbortController().signal
    const result = await iqTestsAPI.runGroup(7, { model_id: 'm', prompt_id: 2 }, events, signal)
    expect(result).toEqual(run)
    expect(events.mock.calls.map(([event]) => event.type)).toEqual(['start', 'retry', 'thinking', 'complete'])
    expect(events).toHaveBeenCalledWith({ type: 'retry', run_id: 44 })
    expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/admin/iq-tests/run/group'), expect.objectContaining({
      body: '{"model_id":"m","prompt_id":2,"group_id":7}',
      headers: expect.objectContaining({ Accept: 'text/event-stream' }),
      signal
    }))
  })
})
