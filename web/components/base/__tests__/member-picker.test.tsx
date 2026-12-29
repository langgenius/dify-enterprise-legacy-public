import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import { enterpriseMemberClient } from '@/services'
import MemberPicker from '../member-picker'

jest.mock('@/services', () => ({
  enterpriseMemberClient: {
    ListMemberOptions: jest.fn(),
    ListMembers: jest.fn(),
  },
}))

const listMemberOptions = jest.mocked(enterpriseMemberClient.ListMemberOptions)
const listMembers = jest.mocked(enterpriseMemberClient.ListMembers)

async function renderPicker(props?: Partial<React.ComponentProps<typeof MemberPicker>>) {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en-US',
    keySeparator: false,
    resources: { 'en-US': { common } },
  })
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  })
  const onChange = props?.onChange ?? jest.fn()
  return {
    onChange,
    ...render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <MemberPicker
            workspaceId="11111111-1111-1111-1111-111111111111"
            excludeMemberId="acc-excluded"
            value={null}
            placeholder="Select member"
            searchPlaceholder="Search email"
            {...props}
            onChange={onChange}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    ),
  }
}

beforeEach(() => {
  listMemberOptions.mockReset()
  listMembers.mockReset()
})

test('uses ListMemberOptions lazily on open, filters excluded member, and selects Account', async () => {
  listMemberOptions.mockResolvedValue({
    data: [
      {
        id: 'acc-excluded',
        name: 'Excluded User',
        email: 'excluded@example.com',
      },
      {
        id: 'acc-1',
        name: 'Alice',
        email: 'alice@example.com',
      },
    ],
    pagination: {
      totalCount: 2,
      perPage: 20,
      currentPage: 1,
      totalPages: 1,
    },
  })

  const user = userEvent.setup()
  const { onChange } = await renderPicker()

  // Lazy: does not query until opened
  expect(listMemberOptions).not.toHaveBeenCalled()
  expect(listMembers).not.toHaveBeenCalled()

  await user.click(screen.getByRole('button', { name: 'Select member' }))

  await waitFor(() => expect(listMemberOptions).toHaveBeenCalledTimes(1))
  expect(listMemberOptions).toHaveBeenCalledWith({
    workspaceId: '11111111-1111-1111-1111-111111111111',
    status: 'active',
    resultsPerPage: 20,
    email: undefined,
    pageNumber: 1,
  })
  expect(listMembers).not.toHaveBeenCalled()

  const aliceOption = await screen.findByText('Alice')
  expect(screen.queryByText('Excluded User')).not.toBeInTheDocument()
  await user.click(aliceOption)

  expect(onChange).toHaveBeenCalledWith({
    id: 'acc-1',
    name: 'Alice',
    email: 'alice@example.com',
  })
})
