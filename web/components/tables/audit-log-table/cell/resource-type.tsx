import { useTranslation } from 'react-i18next'

type ResourceTypeCellProps = {
  resourceType?: string
}
export default function ResourceTypeCell(props: ResourceTypeCellProps) {
  const { t } = useTranslation()
  return <span className='text-muted-foreground'>{t(`options.resourceType.${props.resourceType}`, { ns: 'auditLog' })}</span>
}
