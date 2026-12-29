import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { DialogTitle } from '@radix-ui/react-dialog'
import { useAuditLogStore } from './store'
import Loading from '@/components/loading'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

type AuditLogModalProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export default function AuditLogModal({ open, onOpenChange }: AuditLogModalProps) {
  const { t } = useTranslation()
  const auditLog = useAuditLogStore(s => s.auditLog)
  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className='max-h-[80vh] max-w-[720px] overflow-y-auto'>
      <DialogHeader>
        <DialogTitle className='text-lg font-semibold'>
          {t('title', { ns: 'auditLog' })}
        </DialogTitle>
        <DialogDescription />
      </DialogHeader>
      {auditLog ? <div className='flex flex-col gap-2'>
        <Label>{t('detailDialog.operationTime', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{new Date(auditLog.eventTime!).toLocaleString()}</p>
        </div>
        <Label>{t('detailDialog.workspace', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.name', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.workspace?.workspaceName}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.ID', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.workspace?.workspaceId}</p>
        </div>
        <Label>{t('detailDialog.operator', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.name', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.operator?.operatorName}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.type', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{t(`options.operatorType.${auditLog.operator?.operatorType}`, { ns: 'auditLog' })}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.ID', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.operator?.operatorId}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.ip', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.operator?.ipAddress}</p>
        </div>
        <Label>{t('detailDialog.operation', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.name', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{t(`options.operationType.${auditLog.operation}`, { ns: 'auditLog' })}</p>
        </div>
        <Label>{t('detailDialog.resource', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.name', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.resource?.resourceName}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.resourceType', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{t(`options.resourceType.${auditLog.resourceType}`, { ns: 'auditLog' })}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.ID', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.resource?.resourceId}</p>
        </div>
        <Label>{t('detailDialog.parentResource', { ns: 'auditLog' })}</Label>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.name', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.resource?.parentResource?.resourceName}</p>
        </div>
        <div className='flex items-center pl-4 text-sm text-muted-foreground'>
          <p className="my-0">{t('detailDialog.ID', { ns: 'auditLog' })}</p>
          <p className="my-0 ml-2">{auditLog.resource?.parentResource?.resourceId}</p>
        </div>
      </div> : <Loading />}
      <DialogFooter>
        <DialogClose asChild>
          <Button>{t('close', { ns: 'common' })}</Button>
        </DialogClose>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
