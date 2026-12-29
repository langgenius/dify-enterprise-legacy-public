'use client'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useBrandingInfo } from '@/services/branding'
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'
import Loading from '@/components/loading'
import { useBrandingStore } from './branding-store'
import BrandingForm from './branding-form'
import { useCallback, useEffect } from 'react'
import BrandingInfo from './branding-info'
import type { DeepRequired } from '@/types/common'
import type { BrandingInfo as BrandingInfoType } from '@/server/api/enterprise'

export default function BrandingPage() {
  const { t } = useTranslation()
  const isInEditMode = useBrandingStore(s => s.isInEditMode)
  const setIsInEditMode = useBrandingStore(s => s.setIsInEditMode)
  const setBrandingInfo = useBrandingStore(s => s.setBrandingInfo)

  const { isPending, data: brandingInfo } = useBrandingInfo()

  useEffect(() => {
    if (brandingInfo && brandingInfo.enabled)
      setBrandingInfo(brandingInfo as DeepRequired<BrandingInfoType>)
  }, [brandingInfo, setBrandingInfo])

  const handleEnabled = useCallback(() => {
    setIsInEditMode(true)
    setBrandingInfo({
      ...(brandingInfo as DeepRequired<BrandingInfoType>),
      enabled: true,
    })
  }, [brandingInfo, setBrandingInfo, setIsInEditMode])

  if (isPending)
    return <div className='mt-8'><Loading /></div>
  if (!brandingInfo?.enabled) {
    return <Card className='w-[660px]'>
      <CardHeader>
        <CardDescription>{t('enableTip', { ns: 'branding' })}</CardDescription>
      </CardHeader>
      <CardContent>
        <Button variant='default' onClick={handleEnabled}>{t('enable', { ns: 'common' })}</Button>
      </CardContent>
    </Card>
  }
  if (isInEditMode)
    return <BrandingForm />
  return <BrandingInfo />
}
