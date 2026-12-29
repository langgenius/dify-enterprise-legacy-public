'use client'
import { useCallback, useState } from 'react'
import { useBrandingStore } from './branding-store'
import { Button } from '../ui/button'
import { useTranslation } from 'react-i18next'

export default function BrandingEditButton() {
  const { t } = useTranslation()
  const brandingInfo = useBrandingStore(s => s.brandingInfo)
  const isInEditMode = useBrandingStore(s => s.isInEditMode)
  const setIsInEditMode = useBrandingStore(s => s.setIsInEditMode)
  const brandingForm = useBrandingStore(s => s.brandingForm)

  const [isUpdating, setIsUpdating] = useState(false)

  const handleSubmit = useCallback(async () => {
    setIsUpdating(true)
    await brandingForm?.submit()
    setIsUpdating(false)
  }, [brandingForm])
  const handleReset = useCallback(() => {
    brandingForm?.reset()
    setIsInEditMode(false)
  }, [brandingForm, setIsInEditMode])
  const handleEdit = useCallback(() => {
    setIsInEditMode(true)
  }, [setIsInEditMode])

  if (!brandingInfo.enabled)
    return null
  if (isInEditMode && brandingForm) {
    return <div className='flex items-center gap-2'>
      <Button disabled={isUpdating} variant='secondary' type='reset' onClick={handleReset}>{t('cancel', { ns: 'common' })}</Button>
      <Button disabled={isUpdating} variant='default' type='submit' onClick={handleSubmit}>{t('save', { ns: 'common' })}</Button>
    </div>
  }

  return <Button
    variant='default'
    onClick={handleEdit}
    disabled={isUpdating}
    type='button'
  >
    {t('edit', { ns: 'common' })}
  </Button>
}
