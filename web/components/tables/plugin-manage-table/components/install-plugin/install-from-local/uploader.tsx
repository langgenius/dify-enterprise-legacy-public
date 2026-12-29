'use client'
import { cn } from '@/lib/utils'
import { UploadIcon } from 'lucide-react'
import type { PropsWithChildren } from 'react'
import { useCallback, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

type UploaderProps = PropsWithChildren<{
  accept?: string
  onFileSelectAction?: (file: File | null) => void
  className?: string
}>

export default function Uploader({ accept = '.difypkg', onFileSelectAction, className, children }: UploaderProps) {
  const { t } = useTranslation()
  const [isDragging, setIsDragging] = useState(false)
  const [selectedFile, setSelectedFile] = useState<File | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const handleFile = useCallback((file: File) => {
    if (accept && !file.name.toLowerCase().endsWith(accept.toLowerCase())) {
      return toast.error(t('installPlugin.installFromLocal.invalidFileType', {
        ns: 'pluginManage',
        accept,
      }))
    }

    setSelectedFile(file)
    onFileSelectAction?.(file)
  }, [accept, onFileSelectAction, t])

  const handleClick = useCallback(() => {
    fileInputRef.current?.click()
  }, [])

  const handleFileInputChange = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (file)
      handleFile(file)
    if (fileInputRef.current)
      fileInputRef.current.value = ''
  }, [handleFile])

  const handleDragOver = useCallback((e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    e.stopPropagation()
    setIsDragging(true)
  }, [])

  const handleDragLeave = useCallback((e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    e.stopPropagation()
    setIsDragging(false)
  }, [])

  const handleDrop = useCallback((e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    e.stopPropagation()
    setIsDragging(false)

    const file = e.dataTransfer.files?.[0]
    if (file)
      handleFile(file)
  }, [handleFile])

  return (
    <div
      className={cn(
        'relative flex cursor-pointer flex-col items-center justify-center rounded-lg border border-dashed border-gray-300 bg-gray-50 p-4 transition-colors hover:border-gray-400',
        isDragging && 'opacity-50',
        className,
      )}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
      onClick={handleClick}
    >
      <input
        ref={fileInputRef}
        type="file"
        accept={accept}
        className="hidden"
        onChange={handleFileInputChange}
      />
      {selectedFile && children}
      {!selectedFile && (
        <div className="flex w-full flex-col items-center gap-3 rounded-md text-center">
          <div className="rounded-full p-2">
            <UploadIcon className="size-4 text-muted-foreground" />
          </div>
          <div className="flex flex-col gap-2">
            <p className="text-sm font-medium">
              {t('installPlugin.installFromLocal.uploadTitle', { ns: 'pluginManage' })}
            </p>
            <p className="text-xs text-muted-foreground">
              {t('installPlugin.installFromLocal.uploadDescription', {
                ns: 'pluginManage',
                accept,
              })}
            </p>
          </div>
        </div>
      )}
    </div>
  )
}
