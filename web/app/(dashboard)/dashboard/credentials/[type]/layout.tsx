'use client'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import type { ReactNode } from 'react'

type CredentialsLayoutProps = {
  children: ReactNode,
  params: Promise<{ type: string }>
}

export default function CredentialsLayout({ children }: CredentialsLayoutProps) {
  const { t } = useTranslation()
  const breadcrumbItems = [{
    title: 'Credentials',
    link: '/dashboard/credentials',
  }]

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />
        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'credentials' })}
            description={t('description', { ns: 'credentials' })}
          />
        </div>
        <Separator />
        <div className="flex justify-start gap-4">
          {children}
        </div>
      </div >
    </>
  )
}
