import { Button } from '@/components/ui/button'
import { useTranslation } from 'react-i18next'
import { useAuditLogStore } from '../store'
import type { AuditEvent } from '@/server/api/audit'

type CellActionProps = {
  data: AuditEvent
  showDetailDialog: () => void
}

export default function CellAction(props: CellActionProps) {
  const { showDetailDialog } = props
  const { updateAuditLog } = useAuditLogStore()
  const { t } = useTranslation()
  return <Button variant='ghost' size='sm' className='text-primary' onClick={() => {
    updateAuditLog(props.data)
    showDetailDialog()
  }}>{t('detail', { ns: 'common' })}</Button>
}
