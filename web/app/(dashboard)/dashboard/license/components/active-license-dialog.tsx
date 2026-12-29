import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { useTranslation } from 'react-i18next'
import ActiveLicenseForm from './active-license-form'

type ActiveLicenseDialogProps = {
  open: boolean
  onOpenChange: (isOpen: boolean) => void
}

const ActiveLicenseDialog = ({ open: show, onOpenChange }: ActiveLicenseDialogProps) => {
  const { t } = useTranslation()
  return <Dialog open={show} onOpenChange={onOpenChange}>
    <DialogTrigger asChild><Button>{t('activate', { ns: 'common' })}</Button></DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('add.title', { ns: 'license' })}</DialogTitle>
        <DialogDescription>{t('add.description', { ns: 'license' })}</DialogDescription>
      </DialogHeader>
      <ActiveLicenseForm onSubmit={() => {
        onOpenChange(false)
      }} onCancel={() => {
        onOpenChange(false)
      }} />
    </DialogContent>
  </Dialog >
}

export default ActiveLicenseDialog
