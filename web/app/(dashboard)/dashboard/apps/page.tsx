'use client'

import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { AppTable } from '@/components/app-deploy/apps/app-table'
import { Heading } from '@/components/ui/heading'

export default function AppsPage() {
  const { t } = useTranslation('apps')

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={[{
        title: 'Apps',
        link: '/dashboard/apps',
      }]} />
      <Heading title={t('title')} description={t('description')} />
      <AppTable />
    </div>
  )
}
