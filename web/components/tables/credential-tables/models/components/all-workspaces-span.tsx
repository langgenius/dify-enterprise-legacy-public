import { useTranslation } from 'react-i18next'

export default function AllWorkspacesSpan() {
  const { t } = useTranslation()
  return <span>{t('table.allWorkspaces', { ns: 'credentials' })}</span>
}
