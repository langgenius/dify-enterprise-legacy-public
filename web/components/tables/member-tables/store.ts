import type { AccountDetail } from '@/server/api/enterprise'
import { create } from 'zustand'

type MemberStore = {
  showEditMemberGroupDialog: boolean
  setShowEditMemberGroupDialog: (show: boolean) => void
  member: AccountDetail | null
  updateMember: (member: AccountDetail) => void
}

export const useMemberStore = create<MemberStore>(set => ({
  showEditMemberGroupDialog: false,
  setShowEditMemberGroupDialog: show => set({ showEditMemberGroupDialog: show }),
  member: null,
  updateMember: member => set({ member }),
}))
