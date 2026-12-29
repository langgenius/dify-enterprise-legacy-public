'use client'

import { use } from 'react'
import { EnvironmentDeploymentDetail } from '@/components/app-deploy/environments/environment-deployment-detail'

type EnvironmentDeploymentDetailPageProps = {
  params: Promise<{ id: string }>
}

export default function EnvironmentDeploymentDetailPage({ params }: EnvironmentDeploymentDetailPageProps) {
  const { id } = use(params)
  return <EnvironmentDeploymentDetail environmentId={id} />
}
