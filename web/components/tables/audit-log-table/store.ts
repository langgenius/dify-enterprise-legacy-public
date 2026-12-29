import type { AuditEvent } from '@/server/api/audit'
import { create } from 'zustand'

type AuditLogStore = {
  auditLog: AuditEvent | null
  updateAuditLog: (auditLog: AuditEvent) => void
}

export const useAuditLogStore = create<AuditLogStore>(set => ({
  auditLog: null,
  updateAuditLog: auditLog => set({ auditLog }),
}))
