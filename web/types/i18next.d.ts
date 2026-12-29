import 'i18next'
import type resources from '@/i18n/resources'

declare module 'i18next' {
  type CustomTypeOptions = {
    resources: typeof resources
  }
}
