export const languages = [
  {
    value: 'en-US',
    name: 'English (United States)',
    supported: true,
  },
  {
    value: 'zh-Hans',
    name: '简体中文',
    supported: true,
  },
  {
    value: 'ja-JP',
    name: '日本語',
    supported: true,
  },
] as const

export const LanguagesSupported = languages
  .filter(item => item.supported)
  .map(item => item.value)

export type Locale = (typeof LanguagesSupported)[number]

export const getLanguage = (locale: string) => {
  return locale.replace('-', '_')
}

export type DocLanguage = 'zh' | 'en' | 'ja'

const DOC_LANGUAGE: Record<string, DocLanguage | undefined> = {
  'zh-Hans': 'zh',
  'ja-JP': 'ja',
  'en-US': 'en',
}

export const getDocLanguage = (locale: string): DocLanguage => {
  return DOC_LANGUAGE[locale] || 'en'
}

export type AccessControlTemplateLanguage = 'zh' | 'en' | 'ja'

const ACCESS_CONTROL_TEMPLATE_LANGUAGE_MAP: Record<string, AccessControlTemplateLanguage> = {
  'en-US': 'en',
  'zh-Hans': 'zh',
  'ja-JP': 'ja',
}

export const getAccessControlTemplateLanguage = (locale: string): AccessControlTemplateLanguage => {
  return ACCESS_CONTROL_TEMPLATE_LANGUAGE_MAP[locale] || 'en'
}
