'use client'

import { useTranslation } from 'react-i18next'
import Loading from './index'

export default function PageLoading() {
  const { t } = useTranslation('common')
  return (
    <div role="status" aria-label={t('loading')} className="grid flex-1 place-items-center">
      <Loading />
    </div>
  )
}
