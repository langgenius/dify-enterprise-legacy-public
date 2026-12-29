/**
 * @jest-environment node
 */

import Cookies from 'js-cookie'
import { toast } from 'sonner'
import { downloadLargeFileStream } from '@/lib/utils'
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, HOST_CSRF_COOKIE_NAME } from '@/config/constant'
import { request } from '../base'

jest.mock('@/config', () => ({
  __esModule: true,
  default: jest.fn(() => 'https://api.example.test///'),
}))

jest.mock('@/lib/utils', () => ({
  downloadLargeFileStream: jest.fn(),
}))

jest.mock('sonner', () => ({
  toast: {
    error: jest.fn(),
  },
}))

jest.mock('js-cookie', () => ({
  __esModule: true,
  default: {
    get: jest.fn(),
  },
}))

const fetchMock = jest.fn()
const cookieGet = Cookies.get as unknown as jest.MockedFunction<(name: string) => string | undefined>
const toastError = jest.mocked(toast.error)
const downloadMock = jest.mocked(downloadLargeFileStream)

function response(
  body: string,
  init: {
    status?: number
    statusText?: string
    headers?: Record<string, string>
  } = {},
) {
  const status = init.status ?? 200
  const responseBody = status === 204 && body === '' ? null : body
  return new Response(responseBody, {
    status,
    statusText: init.statusText,
    headers: init.headers,
  })
}

async function send(
  options: Parameters<typeof request>[0],
  requestOptions?: {
    bodyStringify?: boolean
    skipAuthRedirect?: boolean
    silentError?: boolean
    silentErrorReasons?: readonly string[]
  },
) {
  return request(
    options,
    {
      service: 'test',
      method: options.method,
    },
    requestOptions,
  )
}

describe('base request transport contract', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    cookieGet.mockReset()
    toastError.mockReset()
    downloadMock.mockReset()
    globalThis.fetch = fetchMock
    cookieGet.mockReturnValue(undefined)
    const location = {
      pathname: '/',
      href: '',
    }
    Object.defineProperty(globalThis, 'location', {
      configurable: true,
      value: location,
    })
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: { location },
    })
  })

  it('adds the API prefix to relative URLs and preserves complete HTTP URLs', async () => {
    fetchMock
      .mockResolvedValueOnce(response('{"ok":true}'))
      .mockResolvedValueOnce(response('{"ok":true}'))

    await send({
      path: '/relative',
      method: 'GET',
      body: null,
    })
    await send({
      path: 'https://external.example.test/resource',
      method: 'GET',
      body: null,
    })

    expect(fetchMock.mock.calls[0][0]).toBe('https://api.example.test/relative')
    expect(fetchMock.mock.calls[1][0]).toBe('https://external.example.test/resource')
  })

  it('encodes GET parameters and preserves an existing query string', async () => {
    fetchMock.mockResolvedValue(response('{"ok":true}'))

    await send({
      path: '/search?existing=value',
      method: 'GET',
      params: {
        query: 'hello world',
        page: 0,
        enabled: false,
      },
      body: null,
    })

    expect(fetchMock.mock.calls[0][0]).toBe('https://api.example.test/search?existing=value&query=hello%20world&page=0&enabled=false')
  })

  it('uses the CSRF cookie before the host-prefixed fallback and injects the header', async () => {
    fetchMock.mockImplementation(async () => response('{"ok":true}'))
    cookieGet.mockImplementation(name => name === CSRF_COOKIE_NAME ? 'csrf-token' : 'host-token')

    await send({
      path: '/csrf',
      method: 'GET',
      body: null,
    })

    const headers = fetchMock.mock.calls[0][1].headers as Headers
    expect(cookieGet).toHaveBeenCalledWith(CSRF_COOKIE_NAME)
    expect(cookieGet).not.toHaveBeenCalledWith(HOST_CSRF_COOKIE_NAME)
    expect(headers.get(CSRF_HEADER_NAME)).toBe('csrf-token')

    cookieGet.mockReset()
    cookieGet.mockImplementation(name => name === HOST_CSRF_COOKIE_NAME ? 'host-token' : undefined)
    await send({
      path: '/csrf-fallback',
      method: 'GET',
      body: null,
    })

    const fallbackHeaders = fetchMock.mock.calls[1][1].headers as Headers
    expect(cookieGet.mock.calls).toEqual([[CSRF_COOKIE_NAME], [HOST_CSRF_COOKIE_NAME]])
    expect(fallbackHeaders.get(CSRF_HEADER_NAME)).toBe('host-token')
  })

  it('JSON stringifies ordinary object bodies when enabled and leaves FormData untouched', async () => {
    fetchMock
      .mockResolvedValueOnce(response('{"ok":true}'))
      .mockResolvedValueOnce(response('{"ok":true}'))
    const formData = new FormData()
    formData.append('file', 'contents')

    await send(
      {
        path: '/json',
        method: 'POST',
        body: { name: 'value' },
      },
      { bodyStringify: true },
    )
    await send(
      {
        path: '/form',
        method: 'POST',
        body: formData,
      },
      { bodyStringify: true },
    )

    expect(fetchMock.mock.calls[0][1].body).toBe(JSON.stringify({ name: 'value' }))
    expect((fetchMock.mock.calls[0][1].headers as Headers).get('Content-Type')).toBe('application/json')
    expect(fetchMock.mock.calls[1][1].body).toBe(formData)
    expect((fetchMock.mock.calls[1][1].headers as Headers).has('Content-Type')).toBe(false)
  })

  it('redirects unauthorized responses and honors skipAuthRedirect', async () => {
    location.pathname = '/dashboard'
    fetchMock
      .mockResolvedValueOnce(response('{"code":"unauthorized","message":"expired"}', {
        status: 401,
      }))
      .mockResolvedValueOnce(response('{"code":"unauthorized","message":"expired"}', {
        status: 401,
      }))

    await expect(send({
      path: '/private',
      method: 'GET',
      body: null,
    })).rejects.toMatchObject({ code: 'unauthorized' })
    expect(toastError).not.toHaveBeenCalled()
    expect(window.location.href).toBe('/')

    window.location.href = ''
    await expect(send(
      {
        path: '/private',
        method: 'GET',
        body: null,
      },
      { skipAuthRedirect: true },
    )).rejects.toMatchObject({ code: 'unauthorized' })
    expect(toastError).toHaveBeenCalledTimes(1)
    expect(window.location.href).toBe('')
  })

  it('suppresses generic toasts for dialog reasons and reports ordinary API errors', async () => {
    fetchMock
      .mockResolvedValueOnce(response('{"code":"failed","message":"dialog handled","reason":"DIALOG_ERROR"}', {
        status: 400,
      }))
      .mockResolvedValueOnce(response('{"code":"failed","message":"confirmation handled","reason":"license_over_limit_confirmation_required"}', {
        status: 400,
      }))
      .mockResolvedValueOnce(response('{"code":"failed","message":"request failed"}', {
        status: 400,
      }))

    await expect(send({
      path: '/dialog-error',
      method: 'GET',
      body: null,
    })).rejects.toMatchObject({ reason: 'DIALOG_ERROR' })
    expect(toastError).not.toHaveBeenCalled()

    await expect(send({
      path: '/confirmation-error',
      method: 'GET',
      body: null,
    })).rejects.toMatchObject({ reason: 'license_over_limit_confirmation_required' })
    expect(toastError).not.toHaveBeenCalled()

    await expect(send({
      path: '/ordinary-error',
      method: 'GET',
      body: null,
    })).rejects.toMatchObject({ message: 'request failed' })
    expect(toastError).toHaveBeenCalledWith('request failed')
  })

  it('does not silence a known domain error unless this request opts in', async () => {
    const error = {
      code: 'not_found',
      message: 'No synchronization run exists',
      reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND',
    }
    fetchMock.mockResolvedValue(response(JSON.stringify(error), { status: 404 }))

    await expect(send({
      path: '/human-input/im-sync-runs/latest',
      method: 'GET',
    })).rejects.toEqual(error)

    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastError).toHaveBeenCalledWith(error.message)
  })

  it('lets self-reporting reads suppress generic API toasts while preserving the complete rejection', async () => {
    const error = {
      code: 'not_found',
      message: 'The app no longer exists',
      reason: 'APP_NOT_FOUND',
    }
    fetchMock.mockImplementation(async () => response(JSON.stringify(error), { status: 404 }))
    const options = {
      path: '/apps/deleted-app',
      method: 'GET',
      body: null,
    }

    await expect(send(options, {
      silentError: true,
      silentErrorReasons: ['HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND'],
    })).rejects.toEqual(error)
    expect(toastError).not.toHaveBeenCalled()

    await expect(send(options, { silentError: false })).rejects.toEqual(error)
    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastError).toHaveBeenCalledWith(error.message)
  })

  it('keeps the unauthorized redirect when generic and reason-specific error silencing are enabled', async () => {
    location.pathname = '/dashboard/apps/app-1'
    const error = {
      code: 'unauthorized',
      message: 'Session expired',
      reason: 'SESSION_EXPIRED',
    }
    fetchMock.mockResolvedValue(response(JSON.stringify(error), { status: 401 }))

    await expect(send({
      path: '/apps/app-1',
      method: 'GET',
      body: null,
    }, {
      silentError: true,
      silentErrorReasons: [error.reason],
    })).rejects.toEqual(error)

    expect(window.location.href).toBe('/')
    expect(toastError).not.toHaveBeenCalled()
  })

  it('silences an explicitly listed 404 reason but still rejects with the complete error', async () => {
    const error = {
      code: 'not_found',
      message: 'No synchronization run exists',
      reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND',
    }
    fetchMock.mockResolvedValue(response(JSON.stringify(error), { status: 404 }))

    await expect(send({
      path: '/human-input/im-sync-runs/latest',
      method: 'GET',
    }, { silentErrorReasons: [error.reason] })).rejects.toEqual(error)

    expect(toastError).not.toHaveBeenCalled()
  })

  it('continues reporting errors whose reasons are not in the request silence list', async () => {
    const error = {
      code: 'internal',
      message: 'Directory service is unavailable',
      reason: 'DIRECTORY_UNAVAILABLE',
    }
    fetchMock.mockResolvedValue(response(JSON.stringify(error), { status: 500 }))

    await expect(send({
      path: '/human-input/im-sync-runs/latest',
      method: 'GET',
    }, { silentErrorReasons: ['HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND'] })).rejects.toEqual(error)

    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastError).toHaveBeenCalledWith(error.message)
  })

  it('preserves 401 authentication handling even when the reason is in the silence list', async () => {
    location.pathname = '/dashboard/members'
    const error = {
      code: 'unauthorized',
      message: 'Session expired',
      reason: 'HUMAN_INPUT_IM_SYNC_RUN_NOT_FOUND',
    }
    fetchMock.mockImplementation(async () => response(JSON.stringify(error), { status: 401 }))

    await expect(send({
      path: '/human-input/im-sync-runs/latest',
      method: 'GET',
    }, {
      silentErrorReasons: [error.reason],
      skipAuthRedirect: true,
    })).rejects.toEqual(error)
    expect(toastError).toHaveBeenCalledWith(error.message)
    expect(window.location.href).toBe('')

    toastError.mockClear()
    await expect(send({
      path: '/human-input/im-sync-runs/latest',
      method: 'GET',
    }, { silentErrorReasons: [error.reason] })).rejects.toEqual(error)
    expect(window.location.href).toBe('/')
    expect(toastError).not.toHaveBeenCalled()
  })

  it('downloads content-disposition responses and returns image responses directly', async () => {
    const downloadResponse = response('file', {
      headers: {
        'content-disposition': 'attachment; filename="file.txt"',
      },
    })
    const imageResponse = response('image', {
      headers: {
        'content-type': 'image/png',
      },
    })
    fetchMock.mockResolvedValueOnce(downloadResponse).mockResolvedValueOnce(imageResponse)
    downloadMock.mockResolvedValue(undefined)

    await expect(send({
      path: '/download',
      method: 'GET',
      body: null,
    })).resolves.toBeNull()
    await expect(send({
      path: '/image',
      method: 'GET',
      body: null,
    })).resolves.toBe(imageResponse)
    expect(downloadMock).toHaveBeenCalledWith(downloadResponse, { onProgress: undefined })
  })

  it('rejects and shows a toast when fetch fails', async () => {
    const error = new Error('network unavailable')
    fetchMock.mockRejectedValue(error)

    await expect(send({
      path: '/network-error',
      method: 'GET',
      body: null,
    })).rejects.toBe(error)
    expect(toastError).toHaveBeenCalledWith('network unavailable')
  })

  it('treats a 204 or empty response body as a failed JSON parse', async () => {
    fetchMock.mockResolvedValueOnce(response('', { status: 204 })).mockResolvedValueOnce(response(''))

    await expect(send({
      path: '/no-content',
      method: 'GET',
      body: null,
    })).rejects.toThrow()
    await expect(send({
      path: '/empty',
      method: 'GET',
      body: null,
    })).rejects.toThrow()
    expect(toastError).toHaveBeenCalledTimes(2)
  })

  it('returns readable fallback errors for empty or non-JSON 502 responses in normal and silentError modes', async () => {
    fetchMock
      .mockResolvedValueOnce(response('', { status: 502 }))
      .mockResolvedValueOnce(response('', {
        status: 502,
        statusText: 'Bad Gateway',
      }))
      .mockResolvedValueOnce(response('<html><body>502 Bad Gateway</body></html>', {
        status: 502,
        statusText: 'Bad Gateway',
        headers: { 'content-type': 'text/html' },
      }))
      .mockResolvedValueOnce(response('', { status: 502 }))
      .mockResolvedValueOnce(response('<html><body>502 Bad Gateway</body></html>', {
        status: 502,
        headers: { 'content-type': 'text/html' },
      }))

    await expect(send({
      path: '/rbac/roles',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 502,
      message: 'HTTP 502',
    })
    expect(toastError).toHaveBeenNthCalledWith(1, 'HTTP 502')

    await expect(send({
      path: '/rbac/roles',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 502,
      message: 'Bad Gateway',
    })
    expect(toastError).toHaveBeenNthCalledWith(2, 'Bad Gateway')

    await expect(send({
      path: '/rbac/roles',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 502,
      message: 'Bad Gateway',
    })
    expect(toastError).toHaveBeenNthCalledWith(3, 'Bad Gateway')

    toastError.mockClear()

    await expect(send({
      path: '/rbac/roles',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toEqual({
      code: 502,
      message: 'HTTP 502',
    })

    await expect(send({
      path: '/rbac/roles',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toEqual({
      code: 502,
      message: 'HTTP 502',
    })

    expect(toastError).not.toHaveBeenCalled()
  })

  it('normalizes empty/HTML 401, invalid JSON shapes, blank messages, malformed JSON, and application/problem+json at the boundary', async () => {
    fetchMock
      .mockResolvedValueOnce(response('', { status: 401 }))
      .mockResolvedValueOnce(response('<html>Unauthorized</html>', {
        status: 401,
        statusText: 'Unauthorized',
        headers: { 'content-type': 'text/html' },
      }))
      .mockResolvedValueOnce(response('{"reason":{"type":"proxy"}}', {
        status: 502,
        headers: { 'content-type': 'application/json' },
      }))
      .mockResolvedValueOnce(response('{"message":""}', {
        status: 502,
        statusText: 'Bad Gateway',
        headers: { 'content-type': 'application/json' },
      }))
      .mockResolvedValueOnce(response('{"code":"failed","message":"   ","reason":"RATE_LIMITED"}', {
        status: 429,
        headers: { 'content-type': 'application/json' },
      }))
      .mockResolvedValueOnce(response('{"broken":', {
        status: 500,
        headers: { 'content-type': 'application/json' },
      }))
      .mockResolvedValueOnce(response('{"code":503,"message":"RBAC service unavailable","reason":"RBAC_UNAVAILABLE","metadata":{"service":"rbac"}}', {
        status: 503,
        headers: { 'content-type': 'application/problem+json; charset=utf-8' },
      }))

    // Login page (pathname === '/') relies on numeric code === 401 and non-empty message.
    await expect(send({
      path: '/login',
      method: 'POST',
      body: null,
    })).rejects.toEqual({
      code: 401,
      message: 'HTTP 401',
    })
    await expect(send({
      path: '/login',
      method: 'POST',
      body: null,
    })).rejects.toEqual({
      code: 401,
      message: 'Unauthorized',
    })
    expect(toastError).not.toHaveBeenCalled()

    await expect(send({
      path: '/proxy-error',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 502,
      message: 'HTTP 502',
    })
    expect(toastError).toHaveBeenLastCalledWith('HTTP 502')

    await expect(send({
      path: '/blank-message',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 502,
      message: 'Bad Gateway',
    })
    expect(toastError).toHaveBeenLastCalledWith('Bad Gateway')

    await expect(send({
      path: '/blank-message-with-reason',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 'failed',
      message: 'RATE_LIMITED',
      reason: 'RATE_LIMITED',
    })
    expect(toastError).toHaveBeenLastCalledWith('RATE_LIMITED')

    await expect(send({
      path: '/malformed-json',
      method: 'GET',
      body: null,
    })).rejects.toEqual({
      code: 500,
      message: 'HTTP 500',
    })
    expect(toastError).toHaveBeenLastCalledWith('HTTP 500')

    toastError.mockClear()
    await expect(send({
      path: '/problem-json',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toEqual({
      code: 503,
      message: 'RBAC service unavailable',
      reason: 'RBAC_UNAVAILABLE',
      metadata: { service: 'rbac' },
    })
    expect(toastError).not.toHaveBeenCalled()
  })

  it('suppresses toast on network errors and non-JSON error bodies when silentError is true while preserving 401 redirect', async () => {
    const networkErr = new Error('Failed to fetch')
    fetchMock
      .mockRejectedValueOnce(networkErr)
      .mockResolvedValueOnce(response('<html>502 Bad Gateway</html>', { status: 502 }))

    await expect(send({
      path: '/members/m1/workspaces',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toBe(networkErr)

    await expect(send({
      path: '/members/m1/workspaces',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toEqual({
      code: 502,
      message: 'HTTP 502',
    })

    expect(toastError).not.toHaveBeenCalled()

    location.pathname = '/dashboard/members'
    fetchMock.mockResolvedValueOnce(response('Unauthorized', { status: 401 }))
    await expect(send({
      path: '/members/m1/workspaces',
      method: 'GET',
      body: null,
    }, { silentError: true })).rejects.toEqual({
      code: 401,
      message: 'HTTP 401',
    })

    expect(window.location.href).toBe('/')
    expect(toastError).not.toHaveBeenCalled()
  })
})
