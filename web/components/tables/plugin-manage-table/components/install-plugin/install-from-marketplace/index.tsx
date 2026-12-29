import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { memo } from 'react'
import InstallForm from './install-form'
import { Button } from '@/components/ui/button'
import { useTranslation } from 'react-i18next'
import Link from 'next/link'
import { LinkIcon } from 'lucide-react'

type InstallFromMarketplaceProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

const InstallFromMarketplace = ({ open, onOpenChange }: InstallFromMarketplaceProps) => {
  const { t } = useTranslation()
  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className='w-[630px] sm:max-w-[630px]' onPointerDownOutside={(e) => {
      e.preventDefault()
    }} onEscapeKeyDown={(e) => {
      e.preventDefault()
    }}>
      <DialogHeader>
        <DialogTitle>{t('installPlugin.installFromMarketplace.title', { ns: 'pluginManage' })}</DialogTitle>
        <div className='flex justify-between'>
          <DialogDescription>
            {t('installPlugin.installFromMarketplace.description', { ns: 'pluginManage' })}
          </DialogDescription>
          <div className='flex items-center gap-1 text-sm text-primary hover:underline'>
            <LinkIcon className='h-3 w-3' />
            <Link href='https://marketplace.dify.ai/' target='_blank'>{t('installPlugin.installFromMarketplace.marketplace', { ns: 'pluginManage' })}</Link>
          </div>
        </div>
      </DialogHeader>
      <InstallForm onSubmitted={() => onOpenChange(false)}>
        {({ isSubmitting }) => {
          return <DialogFooter className='mt-2 flex gap-2'>
            <DialogClose asChild>
              <Button variant='secondary'>{t('close', { ns: 'common' })}</Button>
            </DialogClose>
            <Button disabled={isSubmitting} loading={isSubmitting} type='submit'>{t('install', { ns: 'common' })}</Button>
          </DialogFooter>
        }}
      </InstallForm>
    </DialogContent>
  </Dialog>
}

export default memo(InstallFromMarketplace)
