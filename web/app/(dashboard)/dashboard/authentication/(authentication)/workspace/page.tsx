'use client'
import React from 'react'
import UserSingleSignOn from '@/components/authentication/user-single-sign-on'
import { Heading } from '@/components/ui/heading'
import { useTranslation } from 'react-i18next'

export default function Page() {
  const { t } = useTranslation()
  return (<>
    <div className="flex items-start justify-between">
      <Heading
        title={t('title', { ns: 'authentication' })}
        description={t('description', { ns: 'authentication' })}
      />
    </div>

    <div className="flex w-[650px] flex-col gap-4">
      <UserSingleSignOn />
    </div>
  </>
  )
}
