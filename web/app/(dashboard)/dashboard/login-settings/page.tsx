'use client'
import React from 'react'
import { useTranslation } from 'react-i18next'
import SystemSingleSignOn from '@/components/authentication/system-single-sign-on'
import { Heading } from '@/components/ui/heading'

export default function Page() {
  const { t } = useTranslation()
  return (<>
    <div className="flex items-start justify-between">
      <Heading
        title={t('title', { ns: 'loginSettings' })}
        description={t('description', { ns: 'loginSettings' })}
      />
    </div>
    <div className="flex w-[768px] flex-col gap-4">
      <SystemSingleSignOn />
    </div>
  </>
  )
}
