import type { InitOptions } from 'i18next'
import { namespacesCamelCase } from './resources'

export function getInitOptions(): InitOptions {
  return {
    load: 'currentOnly',
    fallbackLng: 'en-US',
    partialBundledLanguages: true,
    keySeparator: false, // Use flat keys
    interpolation: { escapeValue: false },
    ns: namespacesCamelCase,
  }
}
