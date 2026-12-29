'use client'
import type { MouseEventHandler } from 'react'
import { Check, ClipboardList } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'

type Props = {
  value: string | undefined | null
  size?: number
  className?: string
  onClick?: MouseEventHandler<HTMLButtonElement>
}

export default function CopyToClipboard({ value, size = 16, className, onClick }: Props) {
  const { t } = useTranslation('common')
  const [isCopied, setIsCopied] = useState(false)
  if (!value)
    return null

  return (
    <button
      type="button"
      aria-label={t(isCopied ? 'copied' : 'copy')}
      className={cn('inline-flex cursor-pointer rounded p-1 hover:bg-gray-100', className)}
      onClick={(event) => {
        onClick?.(event)
        if (isCopied)
          return

        navigator.clipboard
          .writeText(value)
          .then(() => {
            setIsCopied(true)
            setTimeout(() => {
              setIsCopied(false)
            }, 1500)
          })
          .catch(() => {
            toast.error('Failed to copy to clipboard')
          })
      }}
    >
      {isCopied
        ? (
          <Check aria-hidden size={size} />
        )
        : (
          <ClipboardList aria-hidden size={size} />
        )}
    </button>
  )
}
