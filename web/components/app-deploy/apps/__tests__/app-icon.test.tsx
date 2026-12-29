import type { PropsWithChildren } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import { loadEmojiShortcodes } from '@/lib/emoji'
import type { DashboardApp } from '@/services/apps'
import { AppIcon } from '../app-icon'

jest.mock('@/lib/emoji', () => ({ loadEmojiShortcodes: jest.fn() }))

const app = (icon: DashboardApp['icon']): DashboardApp => ({
  appId: 'app-1',
  name: 'App',
  type: 'APP_TYPE_CHAT',
  icon,
  workspace: undefined,
  createdAt: undefined,
  environments: undefined,
})

const emojiApp = (value: string | undefined, background = '') => app({
  type: 'emoji',
  value,
  background,
})

const mockLoadEmojiShortcodes = jest.mocked(loadEmojiShortcodes)
const loadOfficialEmojiShortcodes = jest.requireActual<typeof import('@/lib/emoji')>('@/lib/emoji').loadEmojiShortcodes

let queryClient: QueryClient

function wrapper({ children }: PropsWithChildren) {
  return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
}

describe('AppIcon', () => {
  beforeEach(() => {
    queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    mockLoadEmojiShortcodes.mockReset().mockImplementation(loadOfficialEmojiShortcodes)
  })

  afterEach(() => {
    queryClient.clear()
  })

  it.each([
    ['grinning', '😀'],
    ['thumbsup', '👍\uFE0F'],
    [':grinning:', '😀'],
    [':+1:', '👍\uFE0F'],
    ['heart', '❤️'],
    ['sunny', '☀️'],
    ['female-technologist', '👩‍💻'],
    ['cn', '🇨🇳'],
    ['one', '1️⃣'],
    ['hash', '#️⃣'],
  ])('loads %s as %s from the emojibase snapshot', async (value, native) => {
    const { container } = render(<AppIcon app={emojiApp(value)} />, { wrapper })

    expect(await screen.findByText(native)).toBeInTheDocument()
    expect(container).not.toHaveTextContent(value)
    expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
  })

  it.each(['🤖', '👩🏽‍💻', '🇨🇳'])('renders the native emoji %s without loading data', (value) => {
    render(<AppIcon app={emojiApp(value)} />, { wrapper })

    expect(screen.getByText(value)).toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).not.toHaveBeenCalled()
  })

  it('applies the emoji background and custom size', async () => {
    render(<AppIcon app={emojiApp('grinning', '#FFEAD5')} className="size-12 text-2xl" />, { wrapper })

    const icon = await screen.findByText('😀')
    expect(icon).toHaveStyle({ backgroundColor: '#FFEAD5' })
    expect(icon).toHaveClass('size-12', 'text-2xl')
  })

  it('updates the emoji immediately using cached data when its value changes', async () => {
    const { rerender } = render(<AppIcon app={emojiApp('grinning')} />, { wrapper })
    expect(await screen.findByText('😀')).toBeInTheDocument()

    rerender(<AppIcon app={emojiApp('thumbsup')} />)

    expect(screen.getByText('👍\uFE0F')).toBeInTheDocument()
    expect(screen.queryByText('😀')).not.toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
  })

  it('shares one data request between concurrent app icons', async () => {
    render(<>
      <AppIcon app={emojiApp('grinning')} />
      <AppIcon app={emojiApp('thumbsup')} />
    </>, { wrapper })

    expect(await screen.findByText('😀')).toBeInTheDocument()
    expect(await screen.findByText('👍\uFE0F')).toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
  })

  it('retains cached data beyond the default five-minute garbage collection window', async () => {
    const { unmount } = render(<AppIcon app={emojiApp('grinning')} />, { wrapper })
    expect(await screen.findByText('😀')).toBeInTheDocument()
    jest.useFakeTimers()
    try {
      unmount()
      act(() => { jest.advanceTimersByTime(6 * 60 * 1000) })

      render(<AppIcon app={emojiApp('thumbsup')} />, { wrapper })

      expect(screen.getByText('👍\uFE0F')).toBeInTheDocument()
      expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
    }
    finally {
      jest.useRealTimers()
    }
  })

  it('displays only the current icon when its value changes while data is loading', async () => {
    let resolveData!: (value: Map<string, string>) => void
    mockLoadEmojiShortcodes.mockReturnValueOnce(new Promise((resolve) => { resolveData = resolve }))
    const { container, rerender } = render(<AppIcon app={emojiApp('🤖')} />, { wrapper })

    rerender(<AppIcon app={emojiApp('grinning')} />)
    expect(screen.queryByText('🤖')).not.toBeInTheDocument()
    expect(container.querySelector('svg')).toBeInTheDocument()

    rerender(<AppIcon app={emojiApp('thumbsup')} />)
    await act(async () => { resolveData(await loadOfficialEmojiShortcodes()) })

    expect(await screen.findByText('👍\uFE0F')).toBeInTheDocument()
    expect(screen.queryByText('😀')).not.toBeInTheDocument()
    expect(screen.queryByText('🤖')).not.toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
  })

  it.each(['not-an-emoji', ':not-an-emoji:', '__proto__', 'constructor'])('falls back to the type icon for unknown ID %s', async (value) => {
    const { container } = render(<AppIcon app={emojiApp(value)} />, { wrapper })
    await waitFor(() => expect(queryClient.isFetching()).toBe(0))

    expect(mockLoadEmojiShortcodes).toHaveBeenCalledTimes(1)
    expect(container).toHaveTextContent(/^$/)
    expect(container.querySelector('svg')).toBeInTheDocument()
  })

  it('falls back to the type icon when importing emoji data fails', async () => {
    mockLoadEmojiShortcodes.mockRejectedValueOnce(new Error('Loading emoji data chunk failed'))
    const { container } = render(<AppIcon app={emojiApp('grinning')} />, { wrapper })
    await waitFor(() => expect(queryClient.getQueryCache().getAll()[0]?.state.status).toBe('error'))

    expect(container).toHaveTextContent(/^$/)
    expect(container.querySelector('svg')).toBeInTheDocument()
  })

  it.each(['', undefined])('falls back without loading data for empty value %s', (value) => {
    const { container } = render(<AppIcon app={emojiApp(value)} />, { wrapper })

    expect(container.querySelector('svg')).toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).not.toHaveBeenCalled()
  })

  it.each([
    undefined,
    {
      type: 'image',
      value: 'grinning',
      background: '',
    },
  ])('falls back without loading data for a missing or non-emoji icon', (icon) => {
    const { container } = render(<AppIcon app={app(icon)} />, { wrapper })

    expect(screen.queryByText('😀')).not.toBeInTheDocument()
    expect(container.querySelector('svg')).toBeInTheDocument()
    expect(mockLoadEmojiShortcodes).not.toHaveBeenCalled()
  })
})
