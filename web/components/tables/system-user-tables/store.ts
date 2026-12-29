import type { AccountDetail } from '@/server/api/enterprise'
import { create } from 'zustand'

type SystemUserStore = {
  systemUser: AccountDetail | null
  updateSystemUser: (systemUser: AccountDetail) => void
}

export const useSystemUserStore = create<SystemUserStore>(set => ({
  systemUser: null,
  updateSystemUser: systemUser => set({ systemUser }),
}))
