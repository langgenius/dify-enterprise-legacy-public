import { useTranslation } from 'react-i18next'

type OperationTypeCellProps = {
  operationType?: string
}
export default function OperationTypeCell(props: OperationTypeCellProps) {
  const { t } = useTranslation()
  return <span className='text-muted-foreground' title={t(`options.operationType.${props.operationType}`, { ns: 'auditLog' })}>{t(`options.operationType.${props.operationType}`, { ns: 'auditLog' })}</span>
}
