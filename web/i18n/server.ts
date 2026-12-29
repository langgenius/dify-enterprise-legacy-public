import { cookies, headers } from 'next/headers'
import Negotiator from 'negotiator'
import { match } from '@formatjs/intl-localematcher'
import { LanguagesSupported, type Locale } from './languages'
import { namespacesKebabCase } from './resources'

// Detect locale from Cookie or Accept-Language header
export const getLocaleOnServer = async (): Promise<Locale> => {
  const cookieStore = await cookies()
  const localeCookie = cookieStore.get('locale')

  if (localeCookie?.value && LanguagesSupported.includes(localeCookie.value as Locale))
    return localeCookie.value as Locale

  // Fallback to header detection
  const headersList = await headers()
  const languages = new Negotiator({
    headers: { 'accept-language': headersList.get('accept-language') || '' },
  }).languages()

  try {
    return match(languages, LanguagesSupported, 'en-US') as Locale
  }
  catch {
    return 'en-US'
  }
}

// Get full resources for a specific locale (for hydration)
export const getResources = async (lng: Locale) => {
  const messages: Record<string, any> = {}

  await Promise.all(namespacesKebabCase.map(async (ns) => {
    try {
      // Dynamic import of JSON files
      const mod = await import(`./${lng}/${ns}.json`)
      // Convert kebab-case filename back to camelCase namespace
      messages[ns.replace(/-([a-z])/g, g => g[1].toUpperCase())] = mod.default
    }
    catch {
      // Handle missing files
    }
  }))

  return { [lng]: messages }
}
