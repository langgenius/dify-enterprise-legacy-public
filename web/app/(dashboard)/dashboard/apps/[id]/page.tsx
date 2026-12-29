'use client'

import { use } from 'react'
import { AppDetail } from '@/components/app-deploy/apps/app-detail'

export default function AppDetailPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params)
  return <AppDetail appId={id} />
}
