import { QueryClient, QueryClientProvider, onlineManager } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import memberEn from '@/i18n/en-US/member.json'
import memberJa from '@/i18n/ja-JP/member.json'
import memberZh from '@/i18n/zh-Hans/member.json'
import type { AccountInWorkspace, ListMemberWorkspacesReply } from '@/server/api/enterprise'
import { enterpriseMemberClient } from '@/services'
import WorkspaceHoverCard from '../workspace-hover-card'

jest.mock('@/services', () => ({
  enterpriseMemberClient: {
    ListMemberWorkspaces: jest.fn(),
  },
}))

const listMemberWorkspaces = jest.mocked(enterpriseMemberClient.ListMemberWorkspaces)

const sampleWorkspaces: AccountInWorkspace[] = [
  {
    workspaceId: 'product',
    workspaceName: 'Product Workspace',
  },
  {
    workspaceId: 'support',
    workspaceName: 'Support Workspace',
  },
]

const legacyReply: ListMemberWorkspacesReply = {
  accountId: 'member-1',
  rbacEnabled: false,
  workspaces: [
    {
      workspaceId: 'product',
      workspaceName: 'Product Workspace',
      role: 'owner',
      rbacRoles: [],
    },
    {
      workspaceId: 'support',
      workspaceName: 'Support Workspace',
      role: 'editor',
      rbacRoles: [],
    },
  ],
}

async function createTestProviders(locale: 'en-US' | 'zh-Hans' | 'ja-JP' = 'en-US') {
  const i18n = createInstance()
  await i18n.init({
    lng: locale,
    keySeparator: false,
    resources: {
      'en-US': { member: memberEn },
      'zh-Hans': { member: memberZh },
      'ja-JP': { member: memberJa },
    },
  })
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  })
  return {
    i18n,
    queryClient,
  }
}

async function renderCard(options?: {
  accountId?: string
  workspaces?: AccountInWorkspace[]
  locale?: 'en-US' | 'zh-Hans' | 'ja-JP'
}) {
  const { i18n, queryClient } = await createTestProviders(options?.locale ?? 'en-US')
  const accountId = options && 'accountId' in options ? options.accountId : 'member-1'
  const workspaces = options?.workspaces ?? sampleWorkspaces
  const utils = render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <WorkspaceHoverCard
          key={accountId}
          accountId={accountId}
          workspaces={workspaces}
        />
      </I18nextProvider>
    </QueryClientProvider>,
    { reactStrictMode: true },
  )
  return {
    ...utils,
    i18n,
    queryClient,
  }
}

beforeEach(() => {
  listMemberWorkspaces.mockReset()
  onlineManager.setOnline(true)
})

afterEach(() => {
  onlineManager.setOnline(true)
})

test('lazy-loads on keyboard Enter, focuses first link after async resolve, supports Tab and Escape focus restoration', async () => {
  let resolveFetch!: (value: ListMemberWorkspacesReply) => void
  listMemberWorkspaces.mockReturnValue(new Promise<ListMemberWorkspacesReply>((resolve) => {
    resolveFetch = resolve
  }))

  const user = userEvent.setup()
  await renderCard()

  // Trigger exposes accessible +N count via sr-only text and does not fetch before open.
  const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
  expect(trigger).toHaveTextContent('+1')
  expect(listMemberWorkspaces).not.toHaveBeenCalled()

  await user.tab()
  expect(trigger).toHaveFocus()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  expect(within(dialog).getByRole('status')).toHaveTextContent('Loading workspace roles...')

  resolveFetch(legacyReply)

  const assignments = within(dialog)
  const product = await assignments.findByRole('link', { name: 'Product Workspace owner' })
  await waitFor(() => expect(product).toHaveFocus())

  await user.tab()
  const support = assignments.getByRole('link', { name: 'Support Workspace editor' })
  expect(support).toHaveFocus()
  expect(support).toHaveAttribute('href', '/dashboard/workspaces?workspaceId=support')

  // Escape closes popover and restores focus to trigger without re-opening immediately.
  await user.keyboard('{Escape}')
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(trigger).toHaveFocus()

  expect(listMemberWorkspaces).toHaveBeenCalledTimes(1)
  expect(listMemberWorkspaces).toHaveBeenCalledWith({
    id: 'member-1',
    language: 'en',
  })
})

test('enforces strict 250ms open / 160ms close timer boundaries, keeps focus on pure hover, pins on click, and resets after Escape', async () => {
  listMemberWorkspaces.mockResolvedValue(legacyReply)
  jest.useFakeTimers()
  try {
    const user = userEvent.setup({ advanceTimers: jest.advanceTimersByTime })
    await renderCard()

    const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })

    // Strict 249ms boundary: still closed, 0 fetches.
    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(249)
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(listMemberWorkspaces).not.toHaveBeenCalled()

    // Unhover before 250ms cancels timer completely.
    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(300)
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(listMemberWorkspaces).not.toHaveBeenCalled()

    // Reaching 250ms opens preview without stealing focus.
    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(250)
    })
    const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
    await waitFor(() => expect(listMemberWorkspaces).toHaveBeenCalledTimes(1))
    const productLink = await within(dialog).findByRole('link', { name: 'Product Workspace owner' })
    expect(productLink).not.toHaveFocus()

    // Strict 159ms / 160ms close boundary.
    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(159)
    })
    expect(screen.getByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()
    act(() => {
      jest.advanceTimersByTime(1)
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    // Hover + click pins open beyond close delay and focuses first link.
    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(250)
    })
    await screen.findByRole('dialog', { name: 'Workspace - Role' })
    await user.click(trigger)
    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(200)
    })
    expect(screen.getByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()

    // Escape unpins, restores focus to trigger without re-opening, and allows subsequent hover to auto-close.
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(trigger).toHaveFocus()
    act(() => {
      jest.advanceTimersByTime(300)
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(250)
    })
    expect(await screen.findByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()
    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(160)
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  }
  finally {
    jest.useRealTimers()
  }
})

test.each([
  ['offline', 'button', 'Retry'],
  ['cached', 'link', 'Product Workspace owner'],
  ['failed request', 'button', 'Retry'],
])('focuses the %s preview target when Enter reopens it during the exit animation', async (scenario, role, name) => {
  onlineManager.setOnline(scenario !== 'offline')
  if (scenario === 'failed request')
    listMemberWorkspaces.mockRejectedValue(new Error('404 Not Found'))
  else
    listMemberWorkspaces.mockResolvedValue(legacyReply)
  const user = userEvent.setup()
  await renderCard()

  await user.tab()
  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  await within(dialog).findByRole(role, { name })
  expect(screen.getByRole('button', { name: 'Product Workspace and 1 more' })).toHaveFocus()

  const animation = jest.spyOn(CSSStyleDeclaration.prototype, 'animationName', 'get').mockReturnValue('exit')
  try {
    await user.keyboard('{Escape}')
    expect(dialog).toBeInTheDocument()
    expect(dialog).toHaveAttribute('data-state', 'closed')
    await user.keyboard('{Enter}')
    expect(await within(dialog).findByRole(role, { name })).toHaveFocus()
  }
  finally {
    animation.mockRestore()
  }
})

test('focuses Retry button on error alert and moves focus to first link after keyboard Retry succeeds', async () => {
  let rejectFirst!: (reason?: unknown) => void
  const firstCall = new Promise<ListMemberWorkspacesReply>((_, reject) => {
    rejectFirst = reject
  })
  listMemberWorkspaces
    .mockReturnValueOnce(firstCall)
    .mockResolvedValueOnce(legacyReply)

  const user = userEvent.setup()
  await renderCard()

  await user.tab()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  expect(within(dialog).getByRole('status')).toHaveTextContent('Loading workspace roles...')

  rejectFirst(new Error('502 Bad Gateway'))

  const alert = await within(dialog).findByRole('alert')
  expect(alert).toHaveTextContent('Failed to load workspace roles.')
  const retryButton = within(alert).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(retryButton).toHaveFocus())

  await user.keyboard('{Enter}')

  const productLink = await within(dialog).findByRole('link', { name: 'Product Workspace owner' })
  await waitFor(() => expect(productLink).toHaveFocus())
  expect(listMemberWorkspaces).toHaveBeenCalledTimes(2)
})

test('does not show empty state while query is paused offline', async () => {
  onlineManager.setOnline(false)
  const user = userEvent.setup()
  await renderCard()

  await user.click(screen.getByRole('button', { name: 'Product Workspace and 1 more' }))

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  expect(within(dialog).getByRole('alert')).toHaveTextContent('Failed to load workspace roles.')
  expect(within(dialog).queryByText('No workspaces found')).not.toBeInTheDocument()
})

test('moves focus from Retry to first link after offline reconnect auto-refetches and preserves Escape focus restoration', async () => {
  onlineManager.setOnline(false)
  let resolveFetch!: (value: ListMemberWorkspacesReply) => void
  listMemberWorkspaces.mockImplementation(() => new Promise<ListMemberWorkspacesReply>((resolve) => {
    resolveFetch = resolve
  }))

  const user = userEvent.setup()
  await renderCard()

  const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
  await user.tab()
  expect(trigger).toHaveFocus()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const alert = await within(dialog).findByRole('alert')
  const retryButton = within(alert).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(retryButton).toHaveFocus())
  expect(listMemberWorkspaces).not.toHaveBeenCalled()

  // Reconnect online without clicking Retry: query resumes through loading -> list and preserves focus.
  act(() => {
    onlineManager.setOnline(true)
  })
  await waitFor(() => expect(listMemberWorkspaces).toHaveBeenCalledTimes(1))
  expect(within(dialog).getByRole('status')).toHaveTextContent('Loading workspace roles...')

  resolveFetch(legacyReply)

  const productLink = await within(dialog).findByRole('link', { name: 'Product Workspace owner' })
  await waitFor(() => expect(productLink).toHaveFocus())

  await user.keyboard('{Escape}')
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(trigger).toHaveFocus()
})

test('moves focus from Retry to first link when Retry is pressed while offline before reconnecting', async () => {
  onlineManager.setOnline(false)
  listMemberWorkspaces.mockResolvedValue(legacyReply)

  const user = userEvent.setup()
  await renderCard()

  const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
  await user.tab()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const retryButton = within(dialog).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(retryButton).toHaveFocus())

  await user.keyboard('{Enter}')
  await waitFor(() => expect(retryButton).toHaveFocus())

  act(() => {
    onlineManager.setOnline(true)
  })

  const productLink = await within(dialog).findByRole('link', { name: 'Product Workspace owner' })
  await waitFor(() => expect(productLink).toHaveFocus())
  expect(listMemberWorkspaces).toHaveBeenCalledTimes(1)
  expect(trigger).not.toHaveFocus()
})

test('does not hijack focus when the user moves focus outside while an online reconnect refetch is pending', async () => {
  onlineManager.setOnline(false)
  let resolveFetch!: (value: ListMemberWorkspacesReply) => void
  listMemberWorkspaces.mockImplementation(() => new Promise<ListMemberWorkspacesReply>((resolve) => {
    resolveFetch = resolve
  }))

  const { i18n, queryClient } = await createTestProviders('en-US')
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <div>
          <WorkspaceHoverCard accountId="member-1" workspaces={sampleWorkspaces} />
          <button type="button">Outside action</button>
        </div>
      </I18nextProvider>
    </QueryClientProvider>,
  )

  const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
  const outsideButton = screen.getByRole('button', { name: 'Outside action' })

  await user.tab()
  expect(trigger).toHaveFocus()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const retryButton = within(dialog).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(retryButton).toHaveFocus())

  act(() => {
    onlineManager.setOnline(true)
  })
  await waitFor(() => expect(listMemberWorkspaces).toHaveBeenCalledTimes(1))
  expect(within(dialog).getByRole('status')).toHaveTextContent('Loading workspace roles...')
  expect(dialog).toHaveFocus()

  // User moves focus to an external button while the refetch is still in flight.
  await user.click(outsideButton)
  expect(outsideButton).toHaveFocus()

  act(() => {
    resolveFetch(legacyReply)
  })
  await waitFor(() => expect(outsideButton).toHaveFocus())

  // Even if focus moves to the trigger (which keeps the popover open), resolving must not steal focus back.
  let resolveSecondFetch!: (value: ListMemberWorkspacesReply) => void
  listMemberWorkspaces.mockImplementation(() => new Promise<ListMemberWorkspacesReply>((resolve) => {
    resolveSecondFetch = resolve
  }))
  queryClient.clear()
  onlineManager.setOnline(false)

  await user.click(trigger)
  const secondDialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const secondRetry = within(secondDialog).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(secondRetry).toHaveFocus())

  act(() => {
    onlineManager.setOnline(true)
  })
  await waitFor(() => expect(listMemberWorkspaces).toHaveBeenCalledTimes(2))
  expect(within(secondDialog).getByRole('status')).toHaveTextContent('Loading workspace roles...')

  act(() => {
    trigger.focus()
  })
  expect(trigger).toHaveFocus()
  expect(screen.getByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()

  act(() => {
    resolveSecondFetch(legacyReply)
  })
  await within(secondDialog).findByRole('link', { name: 'Product Workspace owner' })
  expect(trigger).toHaveFocus()
})

test('falls back to popover container focus when online reconnect resolves to an empty workspace list', async () => {
  onlineManager.setOnline(false)
  listMemberWorkspaces.mockResolvedValue({
    accountId: 'member-1',
    rbacEnabled: false,
    workspaces: [],
  })

  const user = userEvent.setup()
  await renderCard()

  const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
  await user.tab()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const retryButton = within(dialog).getByRole('button', { name: 'Retry' })
  await waitFor(() => expect(retryButton).toHaveFocus())

  act(() => {
    onlineManager.setOnline(true)
  })

  await within(dialog).findByText('No workspaces found')
  await waitFor(() => expect(dialog).toHaveFocus())
  expect(document.body).not.toHaveFocus()

  await user.keyboard('{Escape}')
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(trigger).toHaveFocus()
})

test('cleanly closes via Escape while offline without re-opening or sticking pinned', async () => {
  onlineManager.setOnline(false)
  listMemberWorkspaces.mockResolvedValue(legacyReply)
  jest.useFakeTimers()
  try {
    const user = userEvent.setup({ advanceTimers: jest.advanceTimersByTime })
    await renderCard()

    const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })

    await user.tab()
    await user.keyboard('{Enter}')
    const keyboardDialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
    const retryButton = within(keyboardDialog).getByRole('button', { name: 'Retry' })
    await waitFor(() => expect(retryButton).toHaveFocus())

    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(trigger).toHaveFocus()
    act(() => {
      jest.advanceTimersByTime(300)
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // Subsequent hover still auto-closes cleanly (was not left pinned on Escape).
    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(250)
    })
    expect(await screen.findByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()
    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(160)
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  }
  finally {
    jest.useRealTimers()
  }
})

test('keeps focus on an external button throughout pure hover offline reconnect', async () => {
  onlineManager.setOnline(false)
  listMemberWorkspaces.mockResolvedValue(legacyReply)
  jest.useFakeTimers()
  try {
    const { i18n, queryClient } = await createTestProviders('en-US')
    const user = userEvent.setup({ advanceTimers: jest.advanceTimersByTime })
    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <div>
            <button type="button">Outside action</button>
            <WorkspaceHoverCard accountId="member-1" workspaces={sampleWorkspaces} />
          </div>
        </I18nextProvider>
      </QueryClientProvider>,
    )

    const outsideButton = screen.getByRole('button', { name: 'Outside action' })
    const trigger = screen.getByRole('button', { name: 'Product Workspace and 1 more' })
    outsideButton.focus()
    expect(outsideButton).toHaveFocus()

    await user.hover(trigger)
    act(() => {
      jest.advanceTimersByTime(250)
    })
    const hoverDialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
    expect(within(hoverDialog).getByRole('button', { name: 'Retry' })).not.toHaveFocus()
    expect(outsideButton).toHaveFocus()

    act(() => {
      onlineManager.setOnline(true)
    })
    const productLink = await within(hoverDialog).findByRole('link', { name: 'Product Workspace owner' })
    expect(productLink).not.toHaveFocus()
    expect(outsideButton).toHaveFocus()

    await user.unhover(trigger)
    act(() => {
      jest.advanceTimersByTime(160)
    })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(outsideButton).toHaveFocus()
  }
  finally {
    jest.useRealTimers()
  }
})

test('resets open state cleanly when row account key changes', async () => {
  listMemberWorkspaces.mockResolvedValue(legacyReply)
  const user = userEvent.setup()
  const { rerender, i18n, queryClient } = await renderCard({ accountId: 'member-1' })

  await user.click(screen.getByRole('button', { name: 'Product Workspace and 1 more' }))
  expect(await screen.findByRole('dialog', { name: 'Workspace - Role' })).toBeInTheDocument()

  rerender(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <WorkspaceHoverCard
          key="member-2"
          accountId="member-2"
          workspaces={[{
            workspaceId: 'ws-2',
            workspaceName: 'Other Member Workspace',
          }]}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Other Member Workspace' })).toBeInTheDocument()
})

test('renders RBAC multi-role badges, omits unbound roles cleanly, and forwards mapped language', async () => {
  listMemberWorkspaces.mockResolvedValue({
    accountId: 'member-1',
    rbacEnabled: true,
    workspaces: [
      {
        workspaceId: 'product',
        workspaceName: 'Product Workspace',
        role: '',
        rbacRoles: [
          {
            id: 'r1',
            name: 'SuperLongWorkspaceAdministratorRoleNameWithoutSpaces',
          },
          {
            id: 'r2',
            name: 'Auditor',
          },
        ],
      },
      {
        workspaceId: 'support',
        workspaceName: 'Support Workspace',
        role: '',
        rbacRoles: [],
      },
    ],
  })

  const user = userEvent.setup()
  await renderCard({ locale: 'zh-Hans' })

  await user.click(screen.getByRole('button', { name: 'Product Workspace 另有 1 个工作空间' }))

  const dialog = await screen.findByRole('dialog', { name: memberZh['table.Workspace - Role'] })
  const assignments = within(dialog)
  const longBadge = await assignments.findByText('SuperLongWorkspaceAdministratorRoleNameWithoutSpaces')
  expect(longBadge).toHaveClass('whitespace-normal', 'wrap-anywhere')
  expect(assignments.getByText('Auditor')).toBeInTheDocument()

  const supportLink = assignments.getByRole('link', { name: 'Support Workspace' })
  expect(supportLink).toHaveTextContent('Support Workspace')
  expect(supportLink.textContent).not.toContain('undefined')
  expect(supportLink.textContent).not.toContain('-')
  expect(listMemberWorkspaces).toHaveBeenCalledWith({
    id: 'member-1',
    language: 'zh',
  })
})

test('handles proto3 undefined rbacEnabled/role and detached workspaces cleanly', async () => {
  const { container } = await renderCard({ workspaces: [] })
  expect(container).toBeEmptyDOMElement()

  listMemberWorkspaces.mockResolvedValue({
    accountId: 'member-1',
    rbacEnabled: undefined,
    workspaces: [
      {
        workspaceId: undefined,
        workspaceName: 'Detached Workspace',
        role: '',
        rbacRoles: undefined,
      },
      {
        workspaceId: 'support',
        workspaceName: 'Support Workspace',
        role: 'editor',
        rbacRoles: undefined,
      },
    ],
  })

  const user = userEvent.setup()
  await renderCard({
    workspaces: [
      {
        workspaceId: undefined,
        workspaceName: 'Detached Workspace',
      },
      {
        workspaceId: 'support',
        workspaceName: 'Support Workspace',
      },
    ],
  })

  await user.click(screen.getByRole('button', { name: 'Detached Workspace and 1 more' }))

  const dialog = await screen.findByRole('dialog', { name: 'Workspace - Role' })
  const assignments = within(dialog)
  expect(await assignments.findByText('Detached Workspace')).toBeInTheDocument()
  expect(assignments.queryByRole('link', { name: /Detached Workspace/ })).not.toBeInTheDocument()
  expect(assignments.getByRole('link', { name: 'Support Workspace editor' })).toBeInTheDocument()
})
