import type { ComponentProps, ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, screen, render as testingLibraryRender, within } from '@testing-library/react'
import { useApp, useAppActivity } from '@/services/apps'
import { AppDetail } from '../app-detail'

jest.mock('react-i18next', () => {
  const namespaces: Record<string, Record<string, string>> = {
    apps: jest.requireActual('@/i18n/zh-Hans/apps.json'),
    environment: jest.requireActual('@/i18n/zh-Hans/environment.json'),
    dashboard: jest.requireActual('@/i18n/zh-Hans/dashboard.json'),
  }
  const translate = (ns: string) => (key: string, options?: Record<string, unknown>) => {
    const template = namespaces[(options?.ns as string) ?? ns]?.[key] ?? key
    return template.replace(/\{\{(\w+)\}\}/g, (_, name: string) => String(options?.[name] ?? ''))
  }
  const actual = jest.requireActual<typeof import('react-i18next')>('react-i18next')
  const i18n = jest.requireActual<typeof import('i18next')>('i18next').createInstance()
  i18n.init({
    lng: 'zh-Hans',
    resources: { 'zh-Hans': namespaces },
    initAsync: false,
  })
  return {
    useTranslation: (ns = 'dashboard') => ({ t: translate(ns) }),
    Trans: (props: ComponentProps<typeof actual.Trans>) => <actual.Trans {...props} i18n={i18n} />,
  }
})

jest.mock('@/services', () => ({ dashboardAppClient: {} }))

jest.mock('@/services/apps', () => ({
  ...jest.requireActual('@/services/apps'),
  useApp: jest.fn(),
  useAppActivity: jest.fn(),
}))

const mockUseApp = jest.mocked(useApp)
const mockUseAppActivity = jest.mocked(useAppActivity)

function returnActivity(environments: object[] | 'unavailable') {
  mockUseAppActivity.mockReturnValue((environments === 'unavailable'
    ? { isError: true }
    : {
      isError: false,
      data: { environments },
    }) as unknown as ReturnType<typeof useAppActivity>)
}

let queryClient: QueryClient

beforeEach(() => {
  queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  returnActivity([])
})

afterEach(() => queryClient.clear())

function render(ui: ReactNode) {
  return testingLibraryRender(ui, {
    wrapper: ({ children }) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
  })
}

const app = {
  appId: 'app-1',
  name: '客服助手',
  type: 'APP_TYPE_ADVANCED_CHAT',
  workspace: {
    id: 'ws-1',
    displayName: '客服团队',
  },
  creator: {
    id: 'u-1',
    name: '张三',
    email: 'zhang@example.com',
  },
  createdAt: '2026-03-15T00:00:00Z',
  environments: [],
}

const builtIn = {
  builtIn: true,
  status: 'APP_DEPLOYMENT_STATUS_RUNNING',
  version: {
    id: 'v-12',
    version_number: 12,
  },
  versionsBehind: 0,
  deployedAt: '2026-06-20T00:00:00Z',
  access: {
    webApp: {
      enabled: true,
      endpoint: 'https://web.example.com/chat/abc',
    },
    serviceApi: {
      enabled: false,
      endpoint: 'https://api.example.com/v1',
    },
    mcp: {
      enabled: true,
      maskedEndpoint: 'https://api.example.com/mcp/server/••••••/mcp',
    },
    trigger: {
      enabled: true,
      triggers: [
        {
          type: 'DASHBOARD_APP_TRIGGER_TYPE_SCHEDULE',
          title: 'Daily digest',
          status: 'DASHBOARD_APP_TRIGGER_STATUS_ENABLED',
        },
        {
          type: 'DASHBOARD_APP_TRIGGER_TYPE_PLUGIN',
          title: 'Mentioned',
          providerName: 'slack',
          status: 'DASHBOARD_APP_TRIGGER_STATUS_UNAUTHORIZED',
        },
      ],
    },
  },
}

const prod = {
  builtIn: false,
  environment: {
    id: 'env-prod',
    displayName: 'prod',
  },
  status: 'APP_DEPLOYMENT_STATUS_RUNNING',
  version: {
    id: 'v-10',
    version_number: 10,
  },
  versionsBehind: 2,
  deployedAt: '2026-06-20T00:00:00Z',
  access: {
    webApp: {
      enabled: false,
      endpoint: '',
    },
    serviceApi: {
      enabled: true,
      endpoint: 'https://api.example.com/v2',
    },
    mcp: {
      enabled: false,
      maskedEndpoint: '',
    },
    trigger: {
      enabled: false,
      triggers: [],
    },
  },
}

function returnApp(deployments: object[]) {
  mockUseApp.mockReturnValue({
    isLoading: false,
    isError: false,
    data: {
      app,
      deployments,
    },
  } as unknown as ReturnType<typeof useApp>)
}

function pageText() {
  return document.body.textContent ?? ''
}

describe('AppDetail', () => {
  it('lays out an app running only on built-in without ever saying environment', () => {
    returnApp([builtIn])
    returnActivity([{
      builtIn: true,
      invocationCount: '7',
      errorCount: '0',
      lastInvokedAt: '2026-08-12T14:22:00Z',
    }])
    render(<AppDetail appId="app-1" />)

    expect(screen.getByRole('heading', { name: '客服助手' })).toBeInTheDocument()
    expect(screen.getByText('# 12')).toBeInTheDocument()
    expect(screen.getByText('运行中')).toBeInTheDocument()
    expect(pageText()).toContain('发布于')
    expect(screen.queryByText('最新')).not.toBeInTheDocument()
    expect(pageText()).not.toContain('环境')
    expect(screen.getByRole('link', { name: '数据推送' })).toHaveAttribute('href', '/dashboard/otel')
  })

  it('lays out an app that runs nowhere the same way', () => {
    returnApp([])
    render(<AppDetail appId="app-1" />)

    expect(screen.getByText('未部署')).toBeInTheDocument()
    expect(pageText()).not.toContain('环境')
    expect(pageText()).not.toMatch(/\b0\b/)
    expect(pageText()).not.toContain('接入')
  })

  it('gives every live environment a card once any runs outside built-in', () => {
    returnApp([
      builtIn,
      prod,
      {
        builtIn: false,
        environment: {
          id: 'env-staging',
          displayName: 'staging',
        },
        status: 'APP_DEPLOYMENT_STATUS_FAILED',
      },
    ])
    render(<AppDetail appId="app-1" />)

    const overview = screen.getByLabelText('运行总览')
    expect(overview).toHaveTextContent('环境运行中2')
    expect(overview).toHaveTextContent('24h 总调用')
    const cards = screen.getAllByRole('region')
    expect(cards).toHaveLength(3)

    const builtInCard = screen.getByRole('region', { name: '内置' })
    expect(within(builtInCard).getByText('最新')).toBeInTheDocument()
    expect(builtInCard.textContent).toContain('发布于')

    const prodCard = screen.getByRole('region', { name: 'prod' })
    expect(within(prodCard).getByText('# 10')).toBeInTheDocument()
    expect(within(prodCard).getByText('↑ 2')).toBeInTheDocument()
    expect(prodCard.textContent).toContain('部署于')

    const staging = screen.getByRole('region', { name: 'staging' })
    expect(within(staging).getByText('部署失败')).toBeInTheDocument()
    expect(within(staging).queryByText('最新')).not.toBeInTheDocument()
  })

  it('gives each environment its own calls, error rate and last call', () => {
    returnApp([builtIn, prod, {
      builtIn: false,
      environment: {
        id: 'env-staging',
        displayName: 'staging',
      },
      status: 'APP_DEPLOYMENT_STATUS_RUNNING',
    }])
    returnActivity([
      {
        builtIn: true,
        invocationCount: '1240',
        errorCount: '1',
        lastInvokedAt: '2026-06-20T09:14:00Z',
      },
      {
        builtIn: false,
        environmentId: 'env-prod',
        invocationCount: '8',
        errorCount: '1',
        lastInvokedAt: '2026-06-25T08:45:00Z',
      },
      {
        builtIn: false,
        environmentId: 'env-gone',
        invocationCount: '2',
        errorCount: '0',
      },
    ])
    render(<AppDetail appId="app-1" />)

    expect(screen.getByText('1,250')).toBeInTheDocument()
    const builtInCard = screen.getByRole('region', { name: '内置' })
    expect(within(builtInCard).getByText('1,240')).toBeInTheDocument()
    expect(within(builtInCard).getByText('<0.1%')).toBeInTheDocument()
    const prodCard = screen.getByRole('region', { name: 'prod' })
    expect(within(prodCard).getByText('8')).toBeInTheDocument()
    expect(within(prodCard).getByText('12.5%')).toBeInTheDocument()
    expect(prodCard.textContent).toContain(new Date('2026-06-25T08:45:00Z').toLocaleString())
    const staging = screen.getByRole('region', { name: 'staging' })
    expect(within(staging).getByText('0')).toBeInTheDocument()
    // error rate, deployed at and last call
    expect(within(staging).getAllByText('—')).toHaveLength(3)
  })

  it('closes each card with its figures in one row, labels over values', () => {
    returnApp([builtIn, prod])
    returnActivity([{
      builtIn: false,
      environmentId: 'env-prod',
      invocationCount: '8',
      errorCount: '1',
      lastInvokedAt: '2026-06-25T08:45:00Z',
    }])
    render(<AppDetail appId="app-1" />)

    const prodCard = screen.getByRole('region', { name: 'prod' })
    const stats = Array.from(prodCard.querySelectorAll('dl > div')).filter(row => row.querySelector('dt + dd'))
    expect(stats.at(-4)?.parentElement).toBe(prodCard.lastElementChild)
    expect(stats.slice(-4).map(row => row.querySelector('dt')?.textContent)).toEqual(['24h 调用', '24h 错误率', '部署于', '最后调用'])
    expect(stats.at(-1)?.querySelector('dd')).toHaveTextContent(new Date('2026-06-25T08:45:00Z').toLocaleString())
  })

  it('links each figure to the invocation log already narrowed to where it was counted', () => {
    returnApp([builtIn, prod, {
      builtIn: false,
      environment: {
        id: 'env-staging',
        displayName: 'staging',
      },
      status: 'APP_DEPLOYMENT_STATUS_RUNNING',
    }])
    returnActivity([
      {
        builtIn: true,
        invocationCount: '1240',
        errorCount: '1',
      },
      {
        builtIn: false,
        environmentId: 'env-prod',
        invocationCount: '8',
        errorCount: '1',
      },
    ])
    render(<AppDetail appId="app-1" />)

    const logs = '/dashboard/invocation-logs?appId=app-1'
    expect(screen.getByRole('link', { name: '1,248' })).toHaveAttribute('href', logs)
    const builtInCard = screen.getByRole('region', { name: '内置' })
    expect(within(builtInCard).getByRole('link', { name: '1,240' })).toHaveAttribute('href', `${logs}&environmentId=built-in`)
    const prodCard = screen.getByRole('region', { name: 'prod' })
    expect(within(prodCard).getByRole('link', { name: '8' })).toHaveAttribute('href', `${logs}&environmentId=env-prod`)
    expect(within(prodCard).getByRole('link', { name: '12.5%' })).toHaveAttribute('href', `${logs}&environmentId=env-prod`)
    const staging = screen.getByRole('region', { name: 'staging' })
    expect(within(staging).queryAllByRole('link')).toHaveLength(0)
  })

  it('links a single built-in layout to built-in', () => {
    returnApp([builtIn])
    returnActivity([{
      builtIn: true,
      invocationCount: '7',
      errorCount: '0',
    }])
    render(<AppDetail appId="app-1" />)

    expect(screen.getByRole('link', { name: '7' })).toHaveAttribute('href', '/dashboard/invocation-logs?appId=app-1&environmentId=built-in')
  })

  it('shows no figure rather than zero when metrics cannot be read', () => {
    returnApp([builtIn, prod])
    returnActivity('unavailable')
    render(<AppDetail appId="app-1" />)

    expect(pageText()).not.toMatch(/\b0\b|0%/)
    expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(7)
    expect(screen.queryAllByRole('link').filter(link => link.getAttribute('href')?.includes('invocation-logs'))).toHaveLength(0)
  })

  it('shows each environment its own channels and opens an enabled web app', () => {
    returnApp([builtIn, prod])
    render(<AppDetail appId="app-1" />)

    const builtInCard = screen.getByRole('region', { name: '内置' })
    expect(builtInCard.textContent).toMatch(/Web App已启用.*API未启用.*MCP已启用.*Trigger已启用/)
    expect(within(builtInCard).getByRole('link', { name: /Web App/ })).toHaveAttribute('href', 'https://web.example.com/chat/abc')
    expect(within(builtInCard).getByRole('link', { name: /Web App/ })).toHaveAttribute('target', '_blank')

    const prodCard = screen.getByRole('region', { name: 'prod' })
    expect(prodCard.textContent).toMatch(/Web App未启用.*API已启用.*MCP未启用.*Trigger未启用/)
    expect(within(prodCard).queryByRole('link', { name: /Web App|API/ })).not.toBeInTheDocument()
  })

  it('unfolds the endpoints of enabled channels only', () => {
    returnApp([builtIn, prod])
    render(<AppDetail appId="app-1" />)

    const prodCard = screen.getByRole('region', { name: 'prod' })
    expect(within(prodCard).queryByText('https://api.example.com/v2')).not.toBeInTheDocument()
    fireEvent.click(within(prodCard).getByRole('button', { name: '详情' }))
    expect(within(prodCard).getByText('https://api.example.com/v2')).toBeInTheDocument()

    const builtInCard = screen.getByRole('region', { name: '内置' })
    fireEvent.click(within(builtInCard).getByRole('button', { name: '详情' }))
    expect(within(builtInCard).getByText('https://web.example.com/chat/abc')).toBeInTheDocument()
    expect(within(builtInCard).queryByText('https://api.example.com/v1')).not.toBeInTheDocument()
  })

  it('shows the mcp address masked and lists triggers with any status that keeps them from firing', () => {
    returnApp([builtIn, prod])
    render(<AppDetail appId="app-1" />)

    const builtInCard = screen.getByRole('region', { name: '内置' })
    fireEvent.click(within(builtInCard).getByRole('button', { name: '详情' }))
    expect(within(builtInCard).getByText('https://api.example.com/mcp/server/••••••/mcp')).toBeInTheDocument()
    expect(within(builtInCard).getByText('完整地址在 Studio 查看')).toBeInTheDocument()

    const daily = within(builtInCard).getByText('Daily digest').closest('li') as HTMLElement
    expect(daily).toHaveTextContent('定时Daily digest')
    expect(daily).not.toHaveTextContent('未授权')
    const mentioned = within(builtInCard).getByText('Mentioned').closest('li') as HTMLElement
    expect(mentioned).toHaveTextContent('插件Mentionedslack未授权')
  })

  it('says how many triggers an enabled trigger channel has', async () => {
    returnApp([builtIn])
    render(<AppDetail appId="app-1" />)

    fireEvent.focus(screen.getByText('Trigger').closest('[tabindex]') as HTMLElement)
    expect(await screen.findByRole('tooltip')).toHaveTextContent('已启用 · 2 个触发器')
  })

  it.each([
    ['APPDEPLOY_APP_NOT_FOUND'],
    ['VALIDATOR'],
  ])('says the app is gone rather than showing a half-empty page (%s)', (reason) => {
    mockUseApp.mockReturnValue({
      isLoading: false,
      isError: true,
      error: { reason },
    } as unknown as ReturnType<typeof useApp>)
    render(<AppDetail appId="app-1" />)

    expect(screen.getByText('该应用已不存在')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '返回应用列表' })).toHaveAttribute('href', '/dashboard/apps')
    expect(screen.queryByText('发布于')).not.toBeInTheDocument()
    expect(screen.queryByText('应用加载失败')).not.toBeInTheDocument()
  })

  it('offers nothing to change and leaves the admin console only through the web app', () => {
    returnApp([builtIn, prod])
    returnActivity([{
      builtIn: true,
      invocationCount: '3',
      errorCount: '0',
    }])
    render(<AppDetail appId="app-1" />)

    for (const button of screen.queryAllByRole('button'))
      expect(button).toHaveTextContent('详情')
    expect(screen.queryAllByRole('textbox')).toHaveLength(0)
    expect(screen.queryAllByRole('switch')).toHaveLength(0)
    for (const link of screen.getAllByRole('link')) {
      if (link.getAttribute('target') === '_blank')
        expect(link).toHaveTextContent('Web App')
      else
        expect(link.getAttribute('href')).toMatch(/^\/dashboard\//)
    }
    expect(pageText()).not.toMatch(/编辑|编排|发布版本|回滚|删除|API Key|暂停|Studio/)
  })
})
