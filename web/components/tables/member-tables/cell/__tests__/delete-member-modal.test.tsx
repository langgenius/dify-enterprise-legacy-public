import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import common from '@/i18n/en-US/common.json'
import memberEn from '@/i18n/en-US/member.json'
import type { AccountDetail } from '@/server/api/enterprise'
import { enterpriseMemberClient } from '@/services'
import { useMemberStore } from '../../store'
import DeleteMemberModal from '../delete-member-modal'

jest.mock('@/services', () => ({
  enterpriseMemberClient: {
    DeleteMember: jest.fn(),
  },
}))

const deleteMember = jest.mocked(enterpriseMemberClient.DeleteMember)

function makeMember(ownsAnyWorkspace: boolean | undefined): AccountDetail {
  return {
    account: {
      id: 'member-1',
      name: 'Alice',
      email: 'alice@example.com',
    },
    status: 'active',
    createdAt: undefined,
    lastActiveAt: undefined,
    workspaces: [{
      workspaceId: 'ws-1',
      workspaceName: 'Alpha',
    }],
    groups: [],
    ownsAnyWorkspace,
  }
}

async function renderModal(member: AccountDetail) {
  useMemberStore.setState({ member })
  const i18n = createInstance()
  await i18n.init({
    lng: 'en-US',
    keySeparator: false,
    resources: {
      'en-US': {
        common,
        member: memberEn,
      },
    },
  })
  const queryClient = new QueryClient()
  const onClose = jest.fn()
  return {
    onClose,
    ...render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <DeleteMemberModal isOpen onClose={onClose} />
        </I18nextProvider>
      </QueryClientProvider>,
    ),
  }
}

beforeEach(() => {
  deleteMember.mockReset()
  useMemberStore.setState({ member: null })
})

test('blocks deletion when ownsAnyWorkspace is true', async () => {
  await renderModal(makeMember(true))

  expect(screen.getByText('Cannot Delete Alice')).toBeInTheDocument()
  expect(screen.getByText(memberEn['cannotDelete.deleteOwnerTip'])).toBeInTheDocument()
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
  expect(deleteMember).not.toHaveBeenCalled()
})

test('allows deletion confirmation when ownsAnyWorkspace is false', async () => {
  deleteMember.mockResolvedValue({
    account: {
      id: 'member-1',
      name: 'Alice',
      email: 'alice@example.com',
    },
  })
  const user = userEvent.setup()
  const { onClose } = await renderModal(makeMember(false))

  expect(screen.getByText('Delete Alice?')).toBeInTheDocument()
  await user.type(screen.getByRole('textbox'), 'DELETE')
  await user.click(screen.getByRole('button', { name: 'Delete' }))

  expect(deleteMember).toHaveBeenCalledWith({ id: 'member-1' })
  expect(onClose).toHaveBeenCalledTimes(1)
})

test('treats undefined ownsAnyWorkspace as non-owner (proto3 zero-value defensive)', async () => {
  await renderModal(makeMember(undefined))

  expect(screen.getByText('Delete Alice?')).toBeInTheDocument()
  expect(screen.queryByText('Cannot Delete Alice')).not.toBeInTheDocument()
})
