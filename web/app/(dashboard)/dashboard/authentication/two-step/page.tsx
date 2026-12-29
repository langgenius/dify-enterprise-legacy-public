'use client'
import BreadCrumb from '@/components/breadcrumb'
import Loading from '@/components/loading'
import { Heading } from '@/components/ui/heading'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useGlobalStore } from '@/context/global-context'
import { useUpdateMFAStatusGlobal } from '@/services/mfa'
import Link from 'next/link'
import { Suspense, useCallback } from 'react'
import { useTranslation } from 'react-i18next'

export default function TwoStepPage() {
  const breadcrumbItems = [
    {
      title: 'SSO.TwoStep',
      link: '',
    },
  ]
  const { t } = useTranslation()
  const mfaInfo = useGlobalStore(s => s.mfa)

  const { isPending, mutateAsync: updateMFAStatusGlobal } = useUpdateMFAStatusGlobal()
  const handleSwitchChange = useCallback((checked: boolean) => {
    if (isPending) return
    if (checked)
      updateMFAStatusGlobal({ enabled: true })
    else
      updateMFAStatusGlobal({ enabled: false })
  }, [isPending, updateMFAStatusGlobal])
  return <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
    <BreadCrumb items={breadcrumbItems} />

    <div className="flex items-start justify-between">
      <Heading
        title={t('twoStep.title', { ns: 'authentication' })}
        description={t('twoStep.description', { ns: 'authentication' })}
      />
    </div>
    <Separator />
    <div>
      <div className='flex flex-row items-center justify-between'>
        <div>
          <Label className='mb-2'>{t('twoStep.enableTitle', { ns: 'authentication' })}</Label>
          <p className='system-sm text-muted-foreground'>{t('twoStep.enableDescription', { ns: 'authentication' })}</p>
          <p className='system-sm text-muted-foreground'>{t('twoStep.enableDescriptionSecond', { ns: 'authentication' })}</p>
        </div>
        {
          mfaInfo.userEnabled
            ? <Suspense fallback={<Loading />}>
              <Switch disabled={isPending} checked={mfaInfo.globalEnabled} onCheckedChange={handleSwitchChange} />
            </Suspense>
            : <Tooltip>
              <TooltipTrigger asChild>
                <Suspense fallback={<Loading />}>
                  <Switch disabled={true} checked={mfaInfo.globalEnabled} />
                </Suspense>
              </TooltipTrigger>
              <TooltipContent className='p-4'>
                <Label>{t('twoStep.tooltip.title', { ns: 'authentication' })}</Label>
                <div className='flex items-center'>
                  <p>{t('twoStep.tooltip.descriptionStart', { ns: 'authentication' })}</p>
                  <Link className='px-1 text-primary' href="/dashboard/account-security/two-step">{t('enable', { ns: 'common' })}</Link>
                  <p>{t('twoStep.tooltip.descriptionEnd', { ns: 'authentication' })}</p>
                </div>
              </TooltipContent>
            </Tooltip>
        }
      </div>
    </div>
  </div>
}
