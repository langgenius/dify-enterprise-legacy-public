'use client'
import BrandingEditButton from '@/components/branding/branding-edit-button'
import BrandingPage from '@/components/branding/branding-page'
import BreadCrumb from '@/components/breadcrumb'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'

import { useTranslation } from 'react-i18next'

export default function Page() {
  const { t } = useTranslation()
  const breadcrumbItems = [{
    title: 'Branding',
    link: '/dashboard/branding',
  }]
  return <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
    <BreadCrumb items={breadcrumbItems} />
    <div className="flex items-start justify-between">
      <Heading
        title={t('title', { ns: 'branding' })}
        description={t('description', { ns: 'branding' })}
      />
      <BrandingEditButton />
    </div>
    <Separator />
    <BrandingPage />
  </div>
}
