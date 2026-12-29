'use client'

import { useEffect } from 'react'
import { useRouter } from 'next/navigation'
import Loading from '@/components/loading'
import { isEnvironmentManagementEnabled, useEnvironmentCapabilities } from '@/services/environments'

export default function EnvironmentsLayout({ children }: { children: React.ReactNode }) {
  const router = useRouter()
  const capabilitiesQuery = useEnvironmentCapabilities(true)
  const environmentManagementEnabled = isEnvironmentManagementEnabled(capabilitiesQuery.data?.backend)

  useEffect(() => {
    if (capabilitiesQuery.isSuccess && !environmentManagementEnabled)
      router.replace('/dashboard')
  }, [capabilitiesQuery.isSuccess, environmentManagementEnabled, router])

  if (capabilitiesQuery.isError)
    throw capabilitiesQuery.error

  if (!capabilitiesQuery.isSuccess || !environmentManagementEnabled)
    return <div className="flex h-32 items-center justify-center"><Loading /></div>

  return children
}
