'use client'

import BreadCrumb from '@/components/breadcrumb'
import OtelPage from '@/components/otel/otel-page'
import { ParameterConfigDialog } from '@/components/otel/parameter-config-dialog'
import { Button } from '@/components/ui/button'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { Settings } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export default function Page() {
  const { t } = useTranslation()

  const breadcrumbItems = [{
    title: 'Otel',
    link: '/dashboard/otel',
  }]
  return (
    <div className='flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4'>
      <BreadCrumb items={breadcrumbItems} />
      <div className='flex items-end justify-between gap-4'>
        <Heading
          title={t('title', { ns: 'otel' })}
          description={t('description', { ns: 'otel' })}
        />

        <ParameterConfigDialog isInitial={false}>
          <Button variant='outline'>
            <Settings className='mr-1 size-4' />
            {t('dataPush.parameterConfig', { ns: 'otel' })}
          </Button>
        </ParameterConfigDialog>
      </div>
      <Separator />
      <OtelPage />
    </div>
  )
}
