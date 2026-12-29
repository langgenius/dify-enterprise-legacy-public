import userEvent from '@testing-library/user-event'
import { render, screen } from '@testing-library/react'
import EditMemberGroupDialog from '../edit-member-groups'

const mockState = {
  showEditMemberGroupDialog: true,
  setShowEditMemberGroupDialog: jest.fn(),
  member: { account: { id: 'member-1' } },
  updateMember: jest.fn(),
}

const mockJoinedGroups = [
  {
    id: 'group-1',
    name: 'Developers',
    groupSize: 1,
  },
  {
    id: 'group-2',
    name: 'Designers',
    groupSize: 1,
  },
]

jest.mock('../../store', () => ({
  useMemberStore: (selector: (state: typeof mockState) => unknown) => selector(mockState),
}))

jest.mock('@/services/members', () => ({
  useGetJoinedGroups: () => ({
    isPending: false,
    data: { groups: mockJoinedGroups },
  }),
  useUpdateJoinedGroups: () => ({
    isPending: false,
    mutateAsync: jest.fn(),
  }),
}))

jest.mock('@/services/groups', () => ({
  useGetRootGroups: () => ({
    isPending: false,
    data: { groups: [] },
  }),
}))

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, options?: { groupName?: string }) => options?.groupName
      ? `Remove ${options.groupName}`
      : key,
  }),
}))

jest.mock('sonner', () => ({
  toast: { success: jest.fn() },
}))

describe('EditMemberGroupDialog', () => {
  it('removes a group with its named button when activated by keyboard', async () => {
    const user = userEvent.setup()
    render(<EditMemberGroupDialog />)

    const removeButton = screen.getByRole('button', { name: 'Remove Developers' })
    removeButton.focus()
    await user.keyboard('{Enter}')

    expect(screen.queryByText('Developers')).not.toBeInTheDocument()
    expect(screen.getByText('Designers')).toBeInTheDocument()
  })
})
