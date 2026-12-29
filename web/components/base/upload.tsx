'use client'
import { PlusIcon, XIcon } from 'lucide-react'
import { type ChangeEvent, useCallback, useId } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

const DEFAULT_IMAGE_SIZE = 100 * 1024

type UploadProps = {
  value?: string
  size?: number
  onSuccess?: (base64Str: string) => void
}

export default function Upload({ value, size = DEFAULT_IMAGE_SIZE, onSuccess }: UploadProps) {
  const { t } = useTranslation()
  const inputId = useId()
  const handleSelectFile = useCallback((event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    if (!file) return
    event.target.value = ''
    if (file.size > size) {
      toast.error(t('fileSizeLimitTip', {
        ns: 'common',
        count: size / 1024,
      }))
      return
    }
    const reader = new FileReader()
    reader.onload = () => {
      onSuccess?.(reader.result as string)
    }
    reader.readAsDataURL(file)
  }, [onSuccess, size, t])
  if (value) {
    return <div className='group relative inline-flex cursor-pointer items-center justify-center rounded-md border border-gray-300'>
      <img width='100%' height='40' src={value} alt="Uploaded" className='h-10 w-full object-cover' />
      <button type='button' aria-label={t('remove', { ns: 'common' })} className='absolute flex h-full w-full items-center justify-center rounded-md bg-gray-600/75 text-white opacity-0 group-focus-within:opacity-100 group-hover:opacity-100' onClick={() => {
        onSuccess?.('')
      }}>
        <XIcon aria-hidden='true' className='size-4' />
      </button>
    </div>
  }
  return <>
    <input id={inputId} type='file' accept='image/*' className='peer sr-only' aria-label={t('upload', { ns: 'common' })} onChange={handleSelectFile} />
    <label htmlFor={inputId} className='inline-flex size-10 cursor-pointer items-center justify-center rounded-md border border-gray-300 peer-focus-visible:ring-2'>
      <PlusIcon aria-hidden='true' className='size-4' />
      <span className='sr-only'>{t('upload', { ns: 'common' })}</span>
    </label>
  </>
}
