import { useState } from 'react'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AppFilterValue } from '../filters'
import { AppFilters, emptyAppFilters } from '../filters'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

const mockFetchNextPage = jest.fn()
const mockWorkspaceOptions = jest.fn()

jest.mock('@/services/workspaces', () => ({
  useWorkspaceOptions: (search: string) => mockWorkspaceOptions(search),
}))

Element.prototype.scrollIntoView = jest.fn()

function Subject({ onChange }: { onChange?: (value: AppFilterValue) => void }) {
  const [value, setValue] = useState(emptyAppFilters)
  return (
    <AppFilters
      value={value}
      onChange={(next) => {
        setValue(next)
        onChange?.(next)
      }}
    />
  )
}

beforeEach(() => {
  mockFetchNextPage.mockReset()
  mockWorkspaceOptions.mockReset()
  mockWorkspaceOptions.mockReturnValue({
    data: {
      pages: [{
        data: [{
          id: 'support',
          name: 'Support',
        }],
      }],
    },
    hasNextPage: true,
    isFetchingNextPage: false,
    fetchNextPage: mockFetchNextPage,
  })
})

describe('AppFilters', () => {
  it.each([
    {
      label: 'filters.status',
      tabs: 2,
      firstName: 'status.APP_DEPLOYMENT_STATUS_RUNNING',
      secondName: 'status.APP_DEPLOYMENT_STATUS_DEPLOYING',
    },
    {
      label: 'filters.type',
      tabs: 3,
      firstName: 'type.APP_TYPE_CHAT',
      secondName: 'type.APP_TYPE_AGENT_CHAT',
    },
  ])('selects only the focused item in $label and restores focus on Escape', async ({ label, tabs, firstName, secondName }) => {
    const user = userEvent.setup()
    render(<Subject />)
    const trigger = screen.getByRole('button', { name: label })
    for (let index = 0; index < tabs; index++)
      await user.tab()
    expect(trigger).toHaveFocus()

    await user.keyboard('{ArrowDown}')
    const first = screen.getByRole('menuitemcheckbox', { name: firstName })
    const second = screen.getByRole('menuitemcheckbox', { name: secondName })
    await waitFor(() => expect(first).toHaveFocus())

    await user.keyboard('{ArrowDown}')
    await waitFor(() => expect(second).toHaveFocus())
    await user.keyboard('{Enter}')
    expect(second).toBeChecked()
    expect(first).not.toBeChecked()
    expect(second).toHaveFocus()

    await user.keyboard(' ')
    expect(second).not.toBeChecked()
    expect(first).not.toBeChecked()

    await user.keyboard('{ArrowUp}')
    await waitFor(() => expect(first).toHaveFocus())
    await user.keyboard(' ')
    await user.keyboard('{ArrowDown}')
    await waitFor(() => expect(second).toHaveFocus())
    await user.keyboard('{Enter}')
    expect(first).toBeChecked()
    expect(second).toBeChecked()
    expect(within(trigger).getByText('2')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument())
    expect(trigger).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('menuitemcheckbox', { name: firstName })).toBeChecked()
    expect(screen.getByRole('menuitemcheckbox', { name: secondName })).toBeChecked()
  })

  it('supports pointer selection and clearing all selected filters', async () => {
    const user = userEvent.setup()
    const onChange = jest.fn()
    render(<Subject onChange={onChange} />)

    await user.click(screen.getByRole('button', { name: 'filters.status' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'status.APP_DEPLOYMENT_STATUS_FAILED' }))
    await user.click(screen.getByRole('menuitemcheckbox', { name: 'status.APP_DEPLOYMENT_STATUS_ABNORMAL' }))
    expect(onChange).toHaveBeenLastCalledWith({
      ...emptyAppFilters,
      statuses: ['DASHBOARD_APP_STATUS_FILTER_FAILED', 'DASHBOARD_APP_STATUS_FILTER_ABNORMAL'],
    })

    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'filters.reset' }))
    expect(onChange).toHaveBeenLastCalledWith(emptyAppFilters)
    expect(screen.queryByRole('button', { name: 'filters.reset' })).not.toBeInTheDocument()
  })

  it('preserves workspace search, keyboard selection, and loading more options', async () => {
    const user = userEvent.setup()
    const onChange = jest.fn()
    render(<Subject onChange={onChange} />)

    await user.click(screen.getByRole('button', { name: 'filters.workspace' }))
    const search = screen.getByRole('combobox')
    expect(search).toHaveFocus()
    await user.type(search, 'Support')
    await waitFor(() => expect(mockWorkspaceOptions).toHaveBeenLastCalledWith('Support'))
    await user.keyboard('{Enter}')
    expect(onChange).toHaveBeenLastCalledWith({
      ...emptyAppFilters,
      workspaceIds: ['support'],
    })
    expect(screen.getByRole('option', { name: 'Support' })).toHaveAttribute('aria-checked', 'true')
    expect(search).toHaveFocus()

    await user.tab()
    const loadMore = screen.getByRole('button', { name: 'filters.loadMore' })
    expect(loadMore).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(mockFetchNextPage).toHaveBeenCalledTimes(1)
  })
})
