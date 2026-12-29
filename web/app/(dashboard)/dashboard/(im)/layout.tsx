'use client'

import { redirect } from 'next/navigation'
import type { ReactNode } from 'react'
import { ImManagementProvider } from '@/components/im-platform/im-management'
import PageLoading from '@/components/loading/page-loading'
import { useCurrentUser } from '@/services/auth'
import { useGlobalStore } from '@/context/global-context'
import { LicenseStatusEnum } from '@/types/license'

export default function ImLayout({ children }: { children: ReactNode }) {
  const user = useCurrentUser()
  const status = useGlobalStore(state => state.licenseStatus)
  if (status === LicenseStatusEnum.OVER_LIMIT)
    redirect('/dashboard/license')
  if (user.isError)
    throw user.error
  if (!user.data?.id)
    return <PageLoading />

  return <ImManagementProvider key={user.data.id} userId={user.data.id} userName={user.data.name}>{children}</ImManagementProvider>
}
