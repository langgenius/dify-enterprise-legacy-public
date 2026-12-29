'use client'
import { useAuthenticationStore } from '@/components/authentication/store'
import BreadCrumb from '@/components/breadcrumb'
import Loading from '@/components/loading'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useAuthSettings } from '@/services/authentication'
import React, { useEffect } from 'react'

const breadcrumbItems = () => [
  {
    title: 'LoginSettings',
    link: '',
  },
]

export default function Layout({ children }: { children: React.ReactNode }) {
  const { isPending: loading, data: authentication } = useAuthSettings()
  const updateAuthentication = useAuthenticationStore(s => s.updateAuthentication)

  useEffect(() => {
    if (authentication)
      updateAuthentication(authentication)
  }, [authentication, updateAuthentication])

  return (
    <ScrollArea className="max-h-full">
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems()} />
        {loading && <Loading />}
        {!loading && authentication && children}
      </div>
    </ScrollArea>
  )
}
