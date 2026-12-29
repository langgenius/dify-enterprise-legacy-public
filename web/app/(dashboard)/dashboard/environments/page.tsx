'use client'

import { useState } from 'react'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { CreateEnvironmentDialog } from '@/components/app-deploy/environments/create-environment-dialog'
import { EnvironmentTable } from '@/components/app-deploy/environments/environment-table'
import { Button } from '@/components/ui/button'
import { Heading } from '@/components/ui/heading'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useEnvironmentCPUQuota } from '@/services/license'
import { formatMillicores, requireMillicores } from '@/components/app-deploy/environments/cpu'

export default function EnvironmentsPage() {
  const { t } = useTranslation('environment')
  const [createOpen, setCreateOpen] = useState(false)
  const quota = useEnvironmentCPUQuota()
  const limit = quota?.limitMillicores === undefined
    ? undefined
    : requireMillicores(quota.limitMillicores, 'quota.limitMillicores', 100)
  const used = quota?.usedMillicores === undefined
    ? undefined
    : requireMillicores(quota.usedMillicores, 'quota.usedMillicores')
  const free = limit === undefined || used === undefined ? undefined : Math.max(0, limit - used)
  const quotaExhausted = limit !== undefined && used !== undefined && used >= limit
  const createButton = (
    <Button disabled={quotaExhausted} onClick={() => setCreateOpen(true)}>
      <Plus className="mr-1 size-4" />
      {t('actions.create')}
    </Button>
  )

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={[{
        title: 'Environments',
        link: '/dashboard/environments',
      }]} />
      <div className="flex items-start justify-between gap-4">
        <Heading title={t('title')} description={t('description')} />
        <div className="flex flex-none items-center gap-4">
          {free === undefined || limit === undefined
            ? null
            : (
              <span className="text-sm text-muted-foreground">
                {t('quota.available')}{' '}
                <strong className="font-medium text-foreground">
                  {formatMillicores(free)} / {formatMillicores(limit)}
                </strong>
                {' '}vCPU
              </span>
            )}
          {quotaExhausted
            ? (
              <Tooltip>
                <TooltipTrigger asChild>
                  <span className="inline-flex" tabIndex={0}>{createButton}</span>
                </TooltipTrigger>
                <TooltipContent>{t('quota.exhaustedDescription')}</TooltipContent>
              </Tooltip>
            )
            : createButton}
        </div>
      </div>
      <EnvironmentTable />
      <CreateEnvironmentDialog open={createOpen} onOpenChange={setCreateOpen} />
    </div>
  )
}
