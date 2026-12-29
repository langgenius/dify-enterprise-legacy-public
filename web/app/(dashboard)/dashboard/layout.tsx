'use client'
import { SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { AppSidebar } from '@/components/app-sidebar'
import { UserNav } from '@/components/layout/user-nav'
import { LicenseStatus } from '@/components/layout/license-status'
import GlobalStoreProvider from '@/components/global-context-provider'
import { useLoginStatus } from '@/services/auth'
import Loading from '@/components/loading'

export default function DashboardLayout({
  children,
}: {
  children: React.ReactNode
}) {
  const { isLoading: isLoginLoading, data } = useLoginStatus()
  if (isLoginLoading || data?.logged_in === false) {
    return <div className="fixed inset-0 top-0 right-0 bottom-0 left-0 z-30 flex items-center justify-center bg-white">
      <Loading />
    </div>
  }
  return (
    <GlobalStoreProvider>
      <SidebarProvider>
        <AppSidebar />
        <main className="flex flex-1 flex-col overflow-auto">
          <div className="sticky top-0 z-10 flex shrink-0 items-center justify-between border-b bg-white p-2">
            <SidebarTrigger />
            <div className='inline-flex items-center space-x-3'>
              <LicenseStatus />
              <UserNav />
            </div>
          </div>
          {children}
        </main>
      </SidebarProvider>
    </GlobalStoreProvider>
  )
}
