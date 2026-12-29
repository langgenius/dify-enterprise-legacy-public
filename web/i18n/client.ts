'use client'

import { createInstance } from 'i18next'
import { initReactI18next } from 'react-i18next'
import resourcesToBackend from 'i18next-resources-to-backend'
import { getInitOptions } from './settings'
import { kebabCase } from 'es-toolkit/string'
import type { Locale } from './languages'

export function createI18nextInstance(lng: Locale, resources: any) {
  const instance = createInstance()
  instance
    .use(initReactI18next)
    .use(resourcesToBackend((language: string, namespace: string) => {
      return import(`./${language}/${kebabCase(namespace)}.json`)
    }))
    .init({
      ...getInitOptions(),
      lng,
      resources, // Hydrate with server-fetched resources
    })
  return instance
}
