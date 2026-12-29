'use client'
import { Badge } from '@/components/ui/badge'
import { LicenseStatusEnum } from '@/types/license'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useTranslation } from 'react-i18next'
import Link from 'next/link'
import { useLicense } from '@/services/license'
import { useDayjs } from '@/hooks/use-dayjs'
import { useGlobalStore } from '@/context/global-context'
import Loading from '../loading'

const statusStyleMap = {
  [LicenseStatusEnum.ACTIVE]: 'border-green-400 text-green-400',
  [LicenseStatusEnum.EXPIRING]: 'border-orange-400 text-orange-400',
  [LicenseStatusEnum.EXPIRED]: 'border-red-400 text-red-400',
  [LicenseStatusEnum.INACTIVE]: 'border-red-400 text-red-400',
  [LicenseStatusEnum.LOST]: 'border-red-400 text-red-400',
  [LicenseStatusEnum.OVER_LIMIT]: 'border-red-400 text-red-400',
}

export function LicenseStatus() {
  const { t } = useTranslation()
  const status = useGlobalStore(s => s.licenseStatus)
  const { isFetching, data: licenseInfo } = useLicense(status === LicenseStatusEnum.EXPIRING)
  const dayjs = useDayjs()
  if (isFetching || !status || (status === LicenseStatusEnum.EXPIRING && !licenseInfo))
    return <Loading />

  const statusStr = t(`status.${status}`, { ns: 'license' })
  if (status === LicenseStatusEnum.EXPIRING) {
    const days = dayjs(licenseInfo!.license!.expiredAt!).diff(dayjs(), 'day')
    const expiringLabel = days <= 0
      ? t('status.expiringToday', { ns: 'license' })
      : t('status.expiringInDays', {
        ns: 'license',
        count: days,
      })
    return <Tooltip>
      <TooltipTrigger asChild>
        <Link href='/dashboard/license'>
          <Badge variant='outline' className={statusStyleMap[status]}>{expiringLabel}</Badge>
        </Link>
      </TooltipTrigger>
      <TooltipContent>{days <= 0 ? t('expireAtToday', { ns: 'license' }) : t('expireAt', {
        ns: 'license',
        date: days,
      })}</TooltipContent>
    </Tooltip>
  }
  if (status === LicenseStatusEnum.LOST) {
    return <Tooltip>
      <TooltipTrigger asChild>
        <Link href='/dashboard/license'>
          <Badge variant='outline' className={`${statusStyleMap[status]}`}>{statusStr}</Badge>
        </Link>
      </TooltipTrigger>
      <TooltipContent>{t('lost', { ns: 'license' })}</TooltipContent>
    </Tooltip>
  }
  return <Link href='/dashboard/license'><Badge variant='outline' className={`${statusStyleMap[status]}`}>{statusStr}</Badge></Link>
}
