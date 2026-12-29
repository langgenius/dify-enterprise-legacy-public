import type { Metadata } from 'next'
import './globals.css'
import { Toaster } from '@/components/ui/sonner'
import I18nServer from './components/i18n-server'
import QueryInit from './query-init'
import { getLocaleOnServer } from '@/i18n/server'
import { TooltipProvider } from '@/components/ui/tooltip'
import GlobalPublicStoreProvider from '@/components/global-public-context-provider'
import { DatasetAttr } from '@/types/common'

export const metadata: Metadata = {
  title: 'Enterprise Dashboard',
  description: 'The Innovation Engine for Generative AI Applications',
  icons: {
    icon: '/favicon.svg',
    shortcut: '/favicon.svg',
    apple: '/apple-touch-icon.png',
  },
}
export default async function RootLayout({
  children,
}: {
  children: React.ReactNode
}) {
  const locale = await getLocaleOnServer()

  const datasets = {
    [DatasetAttr.API_PREFIX]: process.env.NEXT_PUBLIC_API_PREFIX,
    [DatasetAttr.RELEASE_VERSION]: process.env.NEXT_PUBLIC_RELEASE_VERSION,
    [DatasetAttr.AUDIT_LOG_MAX_SEARCH_INTERVAL]:
      process.env.NEXT_PUBLIC_AUDIT_LOG_MAX_SEARCH_INTERVAL,
    [DatasetAttr.MARKETPLACE_API_PREFIX]:
      process.env.NEXT_PUBLIC_MARKETPLACE_API_PREFIX,
    [DatasetAttr.MARKETPLACE_ENABLED]:
      process.env.NEXT_PUBLIC_MARKETPLACE_ENABLED,
    [DatasetAttr.RESOURCE_GROUP_ENABLED]:
      process.env.NEXT_PUBLIC_RESOURCE_GROUP_ENABLED,
    [DatasetAttr.RBAC_ENABLED]: process.env.RBAC_ENABLED,
  }
  return (
    <html lang={locale ?? 'en'} suppressHydrationWarning data-theme="light">
      <body {...datasets}>
        <QueryInit>
          <GlobalPublicStoreProvider>
            <TooltipProvider>
              <I18nServer locale={locale}>
                {children}
                <Toaster position='top-right' richColors />
              </I18nServer>
            </TooltipProvider>
          </GlobalPublicStoreProvider>
        </QueryInit>
      </body>
    </html>
  )
}
