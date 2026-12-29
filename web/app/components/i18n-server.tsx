import React from 'react'
import I18N from './i18n'
import { getResources } from '@/i18n/server'
import type { Locale } from '@/i18n/languages'

type II18NServerProps = {
  locale: Locale
  children: React.ReactNode
}

const I18NServer = async ({ locale, children }: II18NServerProps) => {
  const resources = await getResources(locale)
  return <I18N locale={locale} resources={resources}>{children}</I18N>
}

export default I18NServer
