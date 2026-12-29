'use client'
import React, { useMemo, useState } from 'react'
import { Button } from '../ui/button'
import { useTranslation } from 'react-i18next'
const HideAndSee = ({ value }: {
  value: string | null | undefined
}) => {
  const { t } = useTranslation()
  const [hide, setHide] = useState(true)
  const maskedValue = useMemo(() => {
    if (!value)
      return '-'
    if (hide)
      return `${value.slice(0, 4)}****${value.slice(-4)}`
    return value
  }, [hide, value])
  return <div className='flex items-center gap-x-2'>
    <span>{maskedValue}</span>
    <Button variant='ghost' className='text-primary' size='sm' onClick={() => setHide(!hide)}>
      {hide ? t('show', { ns: 'common' }) : t('hide', { ns: 'common' })}
    </Button>
  </div>
}
export default React.memo(HideAndSee)
