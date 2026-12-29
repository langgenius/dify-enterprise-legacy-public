'use client'

import type { TFunction } from 'i18next'
import type { WorkflowVersion } from '@/server/api/appdeploy/v1'
import { ReferenceTooltip } from '../reference'

// Dify names a workflow version by what the author marked it, then by the
// ordinal it was published under. Deployments have to read the same way, or the
// same version reads as two different things in the two products.
export function workflowVersionName(version: WorkflowVersion, t: TFunction): string {
  if (version.marked_name)
    return version.marked_name
  if (version.version_number !== undefined)
    return `# ${version.version_number}`
  return t('version.untitled')
}

export function WorkflowVersionCell({ version, t }: {
  version: WorkflowVersion | undefined,
  t: TFunction
}) {
  if (!version)
    return <span className="text-muted-foreground">—</span>

  return (
    <ReferenceTooltip id={version.id}>
      <span className="truncate font-medium">
        {workflowVersionName(version, t)}
      </span>
    </ReferenceTooltip>
  )
}
