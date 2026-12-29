import { type PropsWithChildren, createElement } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import { getMarketplacePluginVersions, searchMarketplacePlugins } from '../client'
import { useGetPluginFromMarketplace, useGetPluginVersionsFromMarketplace } from '../marketplace'

function wrapper({ children }: PropsWithChildren) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return createElement(QueryClientProvider, { client }, children)
}

describe('marketplace client', () => {
  const response = (body: unknown, ok = true, status = 200) => ({
    ok,
    status,
    json: jest.fn().mockResolvedValue(body),
  })

  beforeEach(() => {
    process.env.NEXT_PUBLIC_MARKETPLACE_API_PREFIX = 'https://marketplace.example.com'
  })

  afterEach(() => {
    delete process.env.NEXT_PUBLIC_MARKETPLACE_API_PREFIX
    Reflect.deleteProperty(globalThis, 'fetch')
    jest.restoreAllMocks()
  })

  it('sends the search request with shared options and signal', async () => {
    const controller = new AbortController()
    const payload = {
      data: {
        plugins: [],
        total: 0,
      },
    }
    const fetchMock = jest.fn().mockResolvedValue(response(payload))
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: fetchMock,
    })

    await searchMarketplacePlugins({
      key: 'search',
      page: 2,
      pageSize: 10,
      signal: controller.signal,
    })

    expect(fetchMock).toHaveBeenCalledWith('https://marketplace.example.com/api/v1/plugins/search/advanced', expect.objectContaining({
      method: 'POST',
      credentials: 'same-origin',
      signal: controller.signal,
      headers: {
        'Accept': 'application/json',
        'Content-Type': 'application/json',
        'X-Dify-Version': '999.0.0',
      },
    }))
  })

  it('throws for non-success responses', async () => {
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: jest.fn().mockResolvedValue(response({}, false, 500)),
    })

    await expect(searchMarketplacePlugins({
      page: 1,
      pageSize: 10,
    })).rejects.toThrow('status 500')
  })

  it('propagates JSON parsing failures', async () => {
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: jest.fn().mockResolvedValue({
        ok: true,
        status: 200,
        json: jest.fn().mockRejectedValue(new Error('invalid json')),
      }),
    })

    await expect(getMarketplacePluginVersions({
      pluginId: 'plugin',
      page: 1,
    })).rejects.toThrow('not valid JSON')
  })

  it('sends the versions request with shared options and returns the response data', async () => {
    const controller = new AbortController()
    const versions = [{
      version: '1.0.0',
      checksum: 'checksum',
      status: 'active' as const,
    }]
    const fetchMock = jest.fn().mockResolvedValue(response({ data: { versions } }))
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: fetchMock,
    })

    await expect(getMarketplacePluginVersions({
      pluginId: 'plugin',
      page: 2,
      signal: controller.signal,
    })).resolves.toEqual({ versions })

    expect(fetchMock).toHaveBeenCalledWith('https://marketplace.example.com/api/v1/plugins/plugin/versions?page=2&page_size=50', expect.objectContaining({
      method: 'GET',
      credentials: 'same-origin',
      signal: controller.signal,
      headers: {
        'Accept': 'application/json',
        'Content-Type': 'application/json',
        'X-Dify-Version': '999.0.0',
      },
    }))
  })

  it('exposes additional plugin and version pages when results remain', async () => {
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: jest.fn()
        .mockResolvedValueOnce(response({
          data: {
            plugins: [{ plugin_id: 'plugin' }],
            total: 12,
          },
        }))
        .mockResolvedValueOnce(response({
          data: {
            versions: Array.from({ length: 50 }, () => ({ version: '1.0.0' })),
          },
        })),
    })

    const plugins = renderHook(() => useGetPluginFromMarketplace({ pageSize: 10 }), { wrapper })
    await waitFor(() => expect(plugins.result.current.hasNextPage).toBe(true))

    const versions = renderHook(() => useGetPluginVersionsFromMarketplace('plugin', true), { wrapper })
    await waitFor(() => expect(versions.result.current.hasNextPage).toBe(true))
  })

  it('does not expose additional pages for terminal results', async () => {
    Object.defineProperty(globalThis, 'fetch', {
      configurable: true,
      value: jest.fn()
        .mockResolvedValueOnce(response({
          data: {
            plugins: [],
            total: 0,
          },
        }))
        .mockResolvedValueOnce(response({
          data: {
            plugins: Array.from({ length: 10 }, () => ({ plugin_id: 'plugin' })),
            total: 10,
          },
        }))
        .mockResolvedValueOnce(response({
          data: {
            versions: Array.from({ length: 49 }, () => ({ version: '1.0.0' })),
          },
        })),
    })

    const emptyPlugins = renderHook(() => useGetPluginFromMarketplace({ pageSize: 10 }), { wrapper })
    await waitFor(() => expect(emptyPlugins.result.current.isSuccess).toBe(true))
    expect(emptyPlugins.result.current.hasNextPage).toBeFalsy()

    const boundaryPlugins = renderHook(() => useGetPluginFromMarketplace({ pageSize: 10 }), { wrapper })
    await waitFor(() => expect(boundaryPlugins.result.current.isSuccess).toBe(true))
    expect(boundaryPlugins.result.current.hasNextPage).toBeFalsy()

    const terminalVersions = renderHook(() => useGetPluginVersionsFromMarketplace('plugin', true), { wrapper })
    await waitFor(() => expect(terminalVersions.result.current.isSuccess).toBe(true))
    expect(terminalVersions.result.current.hasNextPage).toBeFalsy()
  })
})
