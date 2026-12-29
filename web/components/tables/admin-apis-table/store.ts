import type { SecretKey } from '@/server/api/enterprise'
import { create } from 'zustand'

type AdminAPIStore = {
  adminAPI: SecretKey | null
  updateAdminAPI: (adminAPI: SecretKey) => void
}

export const useAdminAPIStore = create<AdminAPIStore>(set => ({
  adminAPI: null,
  updateAdminAPI: adminAPI => set({ adminAPI }),
}))
