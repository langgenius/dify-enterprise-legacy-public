'use client'
import React from 'react'
import { useTranslation } from 'react-i18next'
import WebSingleSignOn from '@/components/authentication/web-single-sign-on'
import { Heading } from '@/components/ui/heading'

export default function Page() {
  const { t } = useTranslation()
  return (<>
    <div className="flex items-start justify-between">
      <Heading
        title={t('webApp.title', { ns: 'authentication' })}
        description={t('webApp.description', { ns: 'authentication' })}
      />
    </div>
    <div className="flex w-[650px] flex-col gap-4">
      <WebSingleSignOn />
    </div>
  </>
  )
}
