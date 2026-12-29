import { useTranslation } from 'react-i18next'

type OperatorTypeCellProps = {
  operatorType?: string
}
export default function OperatorTypeCell(props: OperatorTypeCellProps) {
  const { t } = useTranslation()
  return <span className='inline-block w-[100px] text-muted-foreground'>({t(`options.operatorType.${props.operatorType}`, { ns: 'auditLog' })})</span>
}
