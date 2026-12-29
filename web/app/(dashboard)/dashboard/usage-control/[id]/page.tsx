'use client'

import { useState } from 'react'
import { useParams } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { Heading } from '@/components/ui/heading'
import { useAppsInGroup, useResourceGroupById } from '@/services/usage-control'
import { AssociatedApps } from'@/components/usage-control-detail/associated-apps'
import { GroupSettings } from '@/components/usage-control-detail/group-settings'

type TabType = 'apps' | 'settings'

export default function ResourceGroupDetailPage() {
  const { t } = useTranslation()
  const params = useParams()
  const id = params.id as string
  const [activeTab, setActiveTab] = useState<TabType>('apps')

  const { data: resourceGroup } = useResourceGroupById(id)
  const { data: appsData } = useAppsInGroup({
    resourceGroupId: id,
    pageNumber: 1,
    resultsPerPage: 1,
  })

  const breadcrumbItems = [
    {
      title: t('UsageControl', { ns: 'dashboard' }),
      link: '/dashboard/usage-control',
    },
    {
      title: t('ResourceGroupDetail', { ns: 'dashboard' }),
      link: `/dashboard/usage-control/${id}`,
    },
  ]

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8">
      <BreadCrumb items={breadcrumbItems} />
      <Heading
        title={resourceGroup?.name || ''}
        description={resourceGroup?.description || ''}
      />

      <div className="flex gap-2">
        <button
          onClick={() => setActiveTab('apps')}
          className={`border-b-2 pb-1 text-base font-medium ${activeTab === 'apps' ? 'border-blue-500 text-[rgb(51,94,226)]' : 'border-transparent'}`}
        >
          {t('tabs.Apps', { ns: 'usageControl' })} ({appsData?.pagination?.totalCount ?? 0})
        </button>
        <button
          onClick={() => setActiveTab('settings')}
          className={`ml-4 border-b-2 pb-1 text-base font-medium ${activeTab === 'settings' ? 'border-blue-500 text-[rgb(51,94,226)]' : 'border-transparent'}`}>
          {t('tabs.Settings', { ns: 'usageControl' })}
        </button>
      </div>

      <div className="pt-4">
        {activeTab === 'apps' && <AssociatedApps resourceGroupId={id} />}
        {activeTab === 'settings' && <GroupSettings resourceGroupId={id} />}
      </div>
    </div>
  )
}
