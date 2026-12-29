'use client'

import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { ResourceDefaultAccessControl } from '@/components/rbac/access-policy/resource-default-access-control'
import { Heading } from '@/components/ui/heading'

export default function AccessPolicyPage() {
  const { t } = useTranslation()

  const breadcrumbItems = [
    {
      title: 'AccessPolicy',
      link: '/dashboard/rbac/access-policy',
    },
  ]

  return (
    <div className="min-h-0 flex-1 space-y-5 bg-white p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={breadcrumbItems} />

      <div className="max-w-3xl">
        <Heading
          title={t('accessPolicy.title', { ns: 'rbac' })}
          description={t('accessPolicy.description', { ns: 'rbac' })}
        />
      </div>

      <div className="pt-0.5">
        <ResourceDefaultAccessControl />
      </div>
    </div>
  )
}
