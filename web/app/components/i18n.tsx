'use client'

import type { FC } from 'react'
import React, { useMemo } from 'react'
import { I18nextProvider } from 'react-i18next'
import I18NContext from '@/context/i18n'
import type { Locale } from '@/i18n'
import { setLocaleOnClient } from '@/i18n'
import { createI18nextInstance } from '@/i18n/client'

type II18nProps = {
  locale: Locale
  resources: Record<string, any>
  children: React.ReactNode
}

const I18n: FC<II18nProps> = ({
  locale,
  resources,
  children,
}) => {
  const i18n = useMemo(() => {
    return createI18nextInstance(locale, resources)
  }, [locale, resources])

  const handleSetLocale = (newLocale: Locale, reloadPage = true) => {
    setLocaleOnClient(newLocale, reloadPage)
    if (!reloadPage)
      i18n.changeLanguage(newLocale)
  }

  return (
    <I18nextProvider i18n={i18n}>
      <I18NContext.Provider value={{
        locale,
        i18n,
        setLocaleOnClient: handleSetLocale,
      }}>
        {children}
      </I18NContext.Provider>
    </I18nextProvider>
  )
}

export default React.memo(I18n)
