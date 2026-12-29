'use client'
import BreadCrumb from '@/components/breadcrumb'
import { formatMillicores, requireMillicores } from '@/components/app-deploy/environments/cpu'
import Loading from '@/components/loading'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useTranslation } from 'react-i18next'
import ActiveLicenseDialog from './components/active-license-dialog'
import { useClusterInfo, useLicense, useLicenseStatus } from '@/services/license'
import { LicenseProductEnum, LicenseStatusEnum } from '@/types/license'
import type { ResourceQuota } from '@/server/api/enterprise'
import { useEffect, useMemo, useState } from 'react'
import { useDayjs } from '@/hooks/use-dayjs'
import HideAndSee from '@/components/base/hide-and-see'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { InfoCircledIcon } from '@radix-ui/react-icons'

export default function License() {
  const dayjs = useDayjs()
  const { t } = useTranslation()
  const { data: licenseStatus } = useLicenseStatus()
  const { data: clusterInfo, isLoading: isGettingClusterInfo } = useClusterInfo()
  const breadcrumbItems = [{
    title: 'License',
    link: '/dashboard/license',
  }]
  const { isLoading, isError, data: license } = useLicense()
  const [showDialog, setShowDialog] = useState(false)
  const shouldShowLicenseDialog = useMemo(() => {
    return licenseStatus?.status === LicenseStatusEnum.EXPIRED
      || licenseStatus?.status === LicenseStatusEnum.INACTIVE
      || licenseStatus?.status === LicenseStatusEnum.LOST
  }, [licenseStatus?.status])
  useEffect(() => {
    setShowDialog(shouldShowLicenseDialog)
  }, [shouldShowLicenseDialog])

  const product = license?.license?.product
  const isSeatProduct = product === LicenseProductEnum.SEAT
  const isLegacyUnlimited = product === LicenseProductEnum.ENTERPRISE
  const environmentCPUQuota = license?.license?.limits?.environmentCpuQuota
  const environmentCPUUsed = environmentCPUQuota === undefined
    ? undefined
    : requireMillicores(environmentCPUQuota.usedMillicores, 'environmentCpuQuota.usedMillicores')
  const environmentCPULimit = environmentCPUQuota === undefined
    ? undefined
    : requireMillicores(environmentCPUQuota.limitMillicores, 'environmentCpuQuota.limitMillicores', 100)
  const licenseEmptyState = isError
    ? t('lost', { ns: 'license' })
    : t('notFound', { ns: 'license' })
  // A 0 (or unset) limit means unlimited, matching the backend rule where
  // IsAllowed treats limit == 0 as no cap.
  const formatQuotaLimit = (quota?: ResourceQuota) =>
    isLegacyUnlimited || !quota?.limit
      ? t('info.unlimited', { ns: 'license' })
      : quota.limit

  return (
    <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={breadcrumbItems} />

      <div className="flex items-start justify-between">
        <Heading
          title={t('title', { ns: 'license' })}
          description={t('description', { ns: 'license' })}
        />
        <ActiveLicenseDialog open={showDialog} onOpenChange={setShowDialog} />
      </div>
      {licenseStatus?.status === LicenseStatusEnum.OVER_LIMIT && <Alert variant='destructive' className='bg-destructive/5'>
        <InfoCircledIcon className='mr-2 h-4 w-4' />
        <AlertTitle>{t('overLimit.bannerTitle', { ns: 'license' })}</AlertTitle>
        <AlertDescription>
          <p>{t('overLimit.bannerTip', { ns: 'license' })}</p>
        </AlertDescription>
      </Alert>}
      {clusterInfo?.clusterId !== license?.license?.clusterId && <Alert variant='destructive' className='bg-destructive/5'>
        <InfoCircledIcon className='mr-2 h-4 w-4' />
        <AlertTitle>{t('info.licenseInvalid', { ns: 'license' })}</AlertTitle>
        <AlertDescription>
          <p>{t('info.licenseInvalidTip1', { ns: 'license' })}</p>
          <p>{t('info.licenseInvalidTip2', { ns: 'license' })}</p>
          <ul className='list-inside list-disc pl-2'>
            <li className='mt-1'>{t('info.licenseInvalidTip3', { ns: 'license' })}</li>
            <li className='mt-1'>{t('info.licenseInvalidTip4', { ns: 'license' })}</li>
          </ul>
        </AlertDescription>
      </Alert>}
      <Separator />
      {(isLoading || isGettingClusterInfo) ? (
        <div className="flex min-h-96 items-center justify-center">
          <Loading />
        </div>
      ) : license?.license ? <>
        <h4 className='scroll-m-20 text-base font-semibold tracking-tight'>{t('info.activeUntil', { ns: 'license' })}</h4>
        <p className='mt-6 leading-7'>{license.license?.expiredAt ? dayjs(license.license?.expiredAt).format('YYYY-MM-DD HH:mm:ss') : '-'}</p>
        <div className='flex scroll-m-20 items-center gap-x-2 text-base font-semibold tracking-tight'>
          <span>{t('info.licenseId', { ns: 'license' })}</span>
        </div>
        <div className='mt-6 leading-7'>
          <HideAndSee value={license?.license?.uuid} />
        </div>
        <div className='flex scroll-m-20 items-center gap-x-2 text-base font-semibold tracking-tight'>
          <span>{t('info.clusterId', { ns: 'license' })}</span>
        </div>
        <div className='mt-6 leading-7'>
          <HideAndSee value={license?.license?.clusterId} />
        </div>
        {clusterInfo?.clusterId !== license.license.clusterId && <span className='text-sm text-destructive'>{t('info.clusterIdMismatch', { ns: 'license' })}</span>}
        <Separator />
        <h4 className='scroll-m-20 text-base font-semibold tracking-tight'>{t('info.subscription', { ns: 'license' })}</h4>
        <div className='mb-2'>
          <div className='scroll-m-20 font-semibold tracking-tight'>{t('info.workspaces', { ns: 'license' })}</div>
          <h4 className='system-sm text-muted-foreground'>{t('info.workspaceTip', { ns: 'license' })}</h4>
          <div className='space-x-1 leading-7'>
            <span>{license.license?.limits?.workspaces?.used || 0}</span>
            <span>/</span>
            <span>{formatQuotaLimit(license.license?.limits?.workspaces)}</span>
          </div>
        </div>
        {isSeatProduct ? (
          <div className='mb-2'>
            <div className='scroll-m-20 font-semibold tracking-tight'>{t('info.licensedSeats', { ns: 'license' })}</div>
            <h4 className='system-sm text-muted-foreground'>{t('info.licensedSeatsTip', { ns: 'license' })}</h4>
            <div className='space-x-1 leading-7'>
              <span>{license.license?.limits?.licensedSeats?.used || 0}</span>
              <span>/</span>
              <span>{formatQuotaLimit(license.license?.limits?.licensedSeats)}</span>
            </div>
          </div>
        ) : (
          <div className='mb-2'>
            <div className='scroll-m-20 font-semibold tracking-tight'>{t('info.members', { ns: 'license' })}</div>
            <div className='system-sm text-muted-foreground'>{t('info.membersTip', { ns: 'license' })}</div>
            <div className='leading-7'>{isLegacyUnlimited ? t('info.unlimited', { ns: 'license' }) : license.license?.limits?.workspaceMembers}</div>
          </div>
        )}
        <div className='mb-2'>
          <div className='scroll-m-20 font-semibold tracking-tight'>{t('info.environmentCpuQuota', { ns: 'license' })}</div>
          <div className='system-sm text-muted-foreground'>{t('info.environmentCpuQuotaTip', { ns: 'license' })}</div>
          {environmentCPUUsed === undefined || environmentCPULimit === undefined
            ? <div className='text-sm leading-7 text-destructive'>{t('info.environmentCpuQuotaUnavailable', { ns: 'license' })}</div>
            : (
              <div className='space-x-1 leading-7'>
                <span>{formatMillicores(environmentCPUUsed)}</span>
                <span>/</span>
                <span>{formatMillicores(environmentCPULimit)}</span>
                <span>vCPU</span>
              </div>
            )}
        </div>
      </> : <div className="flex min-h-96 items-center justify-center">
        <p>{licenseEmptyState}</p>
      </div>}
    </div>
  )
}
