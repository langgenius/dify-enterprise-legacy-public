'use client'

import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MoreHorizontal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { DeleteAccessPolicyDialog } from '@/components/rbac/access-policy/delete-access-policy-dialog'
import { CreateAccessPolicySetDialog } from '@/components/rbac/access-policy/create-access-policy-set-dialog'
import {
  AGENT_PRESET_ORDER,
  APP_PRESET_ORDER,
  KNOWLEDGE_PRESET_ORDER,
} from '@/components/rbac/access-policy/data/access-policy-row-ids'
import { useAccessPolicyTemplateRoleBindings, useAccessPolicyTemplates, useCopyAccessPolicyTemplate, useDeleteAccessPolicyTemplate, useReplaceAccessPolicyTemplateRoleBindings } from '@/services/access-policy'
import type { AccessPolicyScope } from '@/services/access-policy'
import type { AccessPolicyTemplate } from '@/types/rbac'
import { toast } from 'sonner'
import { useI18N } from '@/context/i18n'
import { getAccessControlTemplateLanguage } from '@/i18n/languages'

type AccessScope = AccessPolicyScope

const rowI18nKeyMap = {
  'agent.full_access': 'fullAccess',
  'agent.can_edit': 'canEdit',
  'agent.can_preview': 'canPreview',
  'agent.can_view_access_point': 'canViewAccessPoint',
  'app.full_access': 'fullAccess',
  'app.can_edit': 'canEdit',
  'app.can_view_and_use': 'canViewMonitoring',
  'app.can_preview': 'canPreview',
  'dataset.full_access': 'fullAccess',
  'dataset.can_edit': 'canEdit',
  'dataset.can_preview': 'canPreview',
} as const

function getCopySuffix(name: string | undefined) {
  if (!name)
    return ''
  const matched = name.match(/(\s+copy(?:\s+\d+)?)$/i)
  return matched?.[1] ?? ''
}

function getPresetAccessPolicyDisplay(
  policy: AccessPolicyTemplate,
  uiRowKey: string | undefined,
  sectionKey: string,
  t: ReturnType<typeof useTranslation>['t'],
) {
  if (uiRowKey) {
    const isCanonicalPreset = !!policy.policyKey && policy.policyKey in rowI18nKeyMap
    const copySuffix = isCanonicalPreset ? '' : getCopySuffix(policy.name)
    return {
      title: `${policy.name ?? ''}${copySuffix}`,
      description: policy.description?.trim()
        ? policy.description
        : t(`${sectionKey}.rows.${uiRowKey}.description`, {
          ns: 'rbac',
          defaultValue: '',
        }),
    }
  }

  return {
    title: policy.name ?? '',
    description: policy.description ?? '',
  }
}

function getPresetAccessPolicyUiRowKey(policy: AccessPolicyTemplate) {
  if (policy.policyKey && policy.policyKey in rowI18nKeyMap)
    return rowI18nKeyMap[policy.policyKey as keyof typeof rowI18nKeyMap]
}

function isBuiltinPolicy(policy: AccessPolicyTemplate) {
  return policy.isBuiltin === true || policy.category === 'global_system_default'
}

type PolicyRowData = {
  policy: AccessPolicyTemplate
  roleIds: string[]
  rowId: string
  uiRowKey?: string
}

type PolicyRowViewProps = {
  title: string
  description: string
  onEdit?: () => void
  onCopy?: () => void
  onDelete?: () => void
  isBuiltin?: boolean
}

function PolicyRowView({ title, description, onEdit, onCopy, onDelete, isBuiltin }: PolicyRowViewProps) {
  const { t } = useTranslation()
  return (
    <div className="flex items-start justify-between gap-4 py-5">
      <div className="min-w-0 flex-1 pr-2">
        <h3 className="text-[0.875rem] leading-snug font-bold text-foreground">
          {title}
        </h3>
        <p className="mt-1.5 text-[0.8125rem] leading-relaxed text-muted-foreground">
          {description}
        </p>
      </div>
      <div className="shrink-0 pt-0.5">
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-8 text-muted-foreground hover:bg-muted/50 hover:text-foreground"
              aria-label={t('accessPolicy.rowActions', { ns: 'rbac' })}
            >
              <MoreHorizontal className="size-4" strokeWidth={1.5} />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-28">
            <DropdownMenuItem className="text-sm" onSelect={() => onEdit?.()}>
              {t('accessPolicy.action.edit', { ns: 'rbac' })}
            </DropdownMenuItem>
            <DropdownMenuItem className="text-sm" onSelect={() => onCopy?.()}>
              {t('accessPolicy.action.copy', { ns: 'rbac' })}
            </DropdownMenuItem>
            {isBuiltin
              ? (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <div>
                      <DropdownMenuItem variant="destructive" className="text-sm" disabled onSelect={() => onDelete?.()}>
                        {t('accessPolicy.action.delete', { ns: 'rbac' })}
                      </DropdownMenuItem>
                    </div>
                  </TooltipTrigger>
                  <TooltipContent sideOffset={6} className="whitespace-nowrap text-muted-foreground">
                    {t('accessPolicy.action.deleteBuiltinTooltip', { ns: 'rbac' })}
                  </TooltipContent>
                </Tooltip>
              )
              : (
                <DropdownMenuItem variant="destructive" className="text-sm" onSelect={() => onDelete?.()}>
                  {t('accessPolicy.action.delete', { ns: 'rbac' })}
                </DropdownMenuItem>
              )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  )
}

type PolicyResourceSectionProps = {
  scope: AccessScope
  hideCreateButton?: boolean
  setCreateSetOpen?: (open: boolean) => void
}

function PolicyResourceSection({ scope, hideCreateButton = false, setCreateSetOpen: externalSetCreateSetOpen }: PolicyResourceSectionProps) {
  const { t } = useTranslation()
  const { locale } = useI18N()
  const language = useMemo(() => getAccessControlTemplateLanguage(locale), [locale])

  const sectionKey = `accessPolicy.${scope}`
  const presetOrder = {
    app: APP_PRESET_ORDER,
    knowledge: KNOWLEDGE_PRESET_ORDER,
    agent: AGENT_PRESET_ORDER,
  }[scope]

  const setCreateSetOpen = externalSetCreateSetOpen ?? (() => {})
  const [editTargetPolicy, setEditTargetPolicy] = useState<AccessPolicyTemplate | null>(null)
  const [deleteTargetPolicy, setDeleteTargetPolicy] = useState<AccessPolicyTemplate | null>(null)
  const { data: policiesData } = useAccessPolicyTemplates(scope, language)
  const policies = useMemo<AccessPolicyTemplate[]>(() => policiesData.data ?? [], [policiesData.data])
  const { data: roleBindingsMap } = useAccessPolicyTemplateRoleBindings(policies)
  const { mutateAsync: replaceRoleBindings } = useReplaceAccessPolicyTemplateRoleBindings()
  const { mutateAsync: copyAccessPolicy } = useCopyAccessPolicyTemplate()
  const { mutateAsync: deleteAccessPolicy } = useDeleteAccessPolicyTemplate()

  const presetOrderMap = useMemo(() => {
    return new Map<string, number>(presetOrder.map((policyKey, index) => [policyKey, index]))
  }, [presetOrder])

  const rows = useMemo<PolicyRowData[]>(() => {
    return [...policies]
      .sort((a, b) => {
        const aBuiltin = isBuiltinPolicy(a)
        const bBuiltin = isBuiltinPolicy(b)
        if (aBuiltin !== bBuiltin)
          return aBuiltin ? -1 : 1

        const aOrder = a.policyKey ? presetOrderMap.get(a.policyKey) : undefined
        const bOrder = b.policyKey ? presetOrderMap.get(b.policyKey) : undefined
        if (aOrder !== undefined || bOrder !== undefined) {
          if (aOrder === undefined)
            return 1
          if (bOrder === undefined)
            return -1
          if (aOrder !== bOrder)
            return aOrder - bOrder
        }

        const aCreatedAt = a.createdAt ? new Date(a.createdAt).getTime() : Number.MAX_SAFE_INTEGER
        const bCreatedAt = b.createdAt ? new Date(b.createdAt).getTime() : Number.MAX_SAFE_INTEGER
        if (aCreatedAt !== bCreatedAt)
          return aCreatedAt - bCreatedAt

        return (a.name ?? '').localeCompare(b.name ?? '')
      })
      .map((policy): PolicyRowData => ({
        policy,
        roleIds: (roleBindingsMap.get(policy.id || '') ?? []).map(binding => binding.roleTemplateId).filter(Boolean) as string[],
        rowId: policy.policyKey ?? policy.id ?? '',
        uiRowKey: getPresetAccessPolicyUiRowKey(policy),
      }))
      .filter(row => !!row.rowId)
  }, [policies, presetOrderMap, roleBindingsMap])

  const handleCopy = useCallback(async (policyId?: string) => {
    if (!policyId)
      return
    try {
      await copyAccessPolicy({
        id: policyId,
        language,
      })
      toast.success(t('accessPolicy.message.copied', { ns: 'rbac' }))
    }
    catch (error) {
      if ((error as { code?: string })?.code === 'unauthorized')
        toast.error(t('detailRole.noPermission', { ns: 'rbac' }))
    }
  }, [copyAccessPolicy, language, t])

  const handleDelete = useCallback(async (policyId?: string) => {
    if (!policyId)
      return
    try {
      const target = rows.find(row => row.policy.id === policyId)
      if ((target?.roleIds?.length ?? 0) > 0) {
        await replaceRoleBindings({
          id: policyId,
          roleTemplateIds: [],
        })
      }
      await deleteAccessPolicy({
        id: policyId,
        scope,
      })
      toast.success(t('accessPolicy.message.deleted', { ns: 'rbac' }))
    }
    catch (error) {
      if ((error as { code?: string })?.code === 'unauthorized')
        toast.error(t('detailRole.noPermission', { ns: 'rbac' }))
      else if ((error as { code?: number })?.code === 409)
        toast.error(t('accessPolicy.message.inUse', { ns: 'rbac' }))
    }
  }, [deleteAccessPolicy, replaceRoleBindings, rows, scope, t])

  const handleEdit = useCallback((policy: AccessPolicyTemplate) => {
    window.setTimeout(() => {
      setEditTargetPolicy(policy)
    }, 0)
  }, [])

  return (
    <section className="overflow-hidden bg-white">
      {!hideCreateButton && (
        <div className="flex justify-end px-5 py-3.5">
          <Button
            type="button"
            variant="outline"
            className="h-8 border-border bg-white px-3.5 text-[0.8125rem] font-medium text-foreground shadow-none hover:bg-zinc-50/80"
            onClick={() => setCreateSetOpen(true)}
          >
            {t(`${sectionKey}.createSet`, { ns: 'rbac' })}
          </Button>
        </div>
      )}
      <div className="bg-white px-1 sm:px-0">
        {rows.map(({ policy, rowId, uiRowKey }) => {
          const display = getPresetAccessPolicyDisplay(policy, uiRowKey, sectionKey, t)
          return (
            <div key={rowId} className="border-b border-border bg-white px-3 sm:px-5">
              <PolicyRowView
                title={display.title}
                description={display.description}
                onEdit={() => handleEdit(policy)}
                onCopy={() => handleCopy(policy.id)}
                onDelete={() => setDeleteTargetPolicy(policy)}
                isBuiltin={policy.isBuiltin}
              />
            </div>
          )
        })}
      </div>
      {deleteTargetPolicy !== null
        ? (
          <DeleteAccessPolicyDialog
            open
            policyName={deleteTargetPolicy.name ?? ''}
            onOpenChange={(o) => {
              if (!o)
                setDeleteTargetPolicy(null)
            }}
            onConfirm={() => {
              handleDelete(deleteTargetPolicy.id)
              setDeleteTargetPolicy(null)
            }}
          />
        )
        : null}
      {editTargetPolicy !== null
        ? (
          <CreateAccessPolicySetDialog
            key={`edit-${editTargetPolicy.id}`}
            open
            onOpenChange={(o) => {
              if (!o)
                setEditTargetPolicy(null)
            }}
            scope={scope}
            mode="edit"
            initialValue={{
              id: editTargetPolicy.id,
              isBuiltin: editTargetPolicy.isBuiltin,
              name: editTargetPolicy.name,
              description: editTargetPolicy.description,
              permissionKeys: editTargetPolicy.permissionKeys ?? [],
            }}
            onConfirm={() => {
              setEditTargetPolicy(null)
              toast.success(t('accessPolicy.message.updated', { ns: 'rbac' }))
            }}
          />
        )
        : null}
    </section>
  )
}

export function ResourceDefaultAccessControl() {
  const { t } = useTranslation()
  const [activeTab, setActiveTab] = useState<AccessPolicyScope>('app')
  const [createSetOpen, setCreateSetOpen] = useState(false)

  return (
    <Tabs value={activeTab} onValueChange={v => setActiveTab(v as AccessPolicyScope)} className="gap-0">
      <div className="flex items-center justify-between">
        <TabsList className="h-auto w-fit justify-start gap-5 rounded-none bg-transparent p-0">
          <TabsTrigger
            value="app"
            className="h-auto flex-none rounded-none border-0 border-b-2 border-transparent px-0 pt-0 pb-2 text-[0.875rem] font-semibold text-foreground/80 shadow-none data-[state=active]:border-[#155EEF] data-[state=active]:bg-transparent data-[state=active]:text-[#155EEF] data-[state=active]:shadow-none"
          >
            {t('accessPolicy.app.sectionTitle', { ns: 'rbac' })}
          </TabsTrigger>
          <TabsTrigger
            value="knowledge"
            className="h-auto flex-none rounded-none border-0 border-b-2 border-transparent px-0 pt-0 pb-2 text-[0.875rem] font-semibold text-foreground/80 shadow-none data-[state=active]:border-[#155EEF] data-[state=active]:bg-transparent data-[state=active]:text-[#155EEF] data-[state=active]:shadow-none"
          >
            {t('accessPolicy.knowledge.sectionTitle', { ns: 'rbac' })}
          </TabsTrigger>
          <TabsTrigger
            value="agent"
            className="h-auto flex-none rounded-none border-0 border-b-2 border-transparent px-0 pt-0 pb-2 text-[0.875rem] font-semibold text-foreground/80 shadow-none data-[state=active]:border-[#155EEF] data-[state=active]:bg-transparent data-[state=active]:text-[#155EEF] data-[state=active]:shadow-none"
          >
            {t('accessPolicy.agent.sectionTitle', { ns: 'rbac' })}
          </TabsTrigger>
        </TabsList>
        <Button
          type="button"
          variant="outline"
          className="mr-5 h-8 border-border bg-white px-3.5 text-[0.8125rem] font-medium text-foreground shadow-none hover:bg-zinc-50/80"
          onClick={() => setCreateSetOpen(true)}
        >
          {t(`accessPolicy.${activeTab}.createSet`, { ns: 'rbac' })}
        </Button>
      </div>
      <TabsContent value="app" className="mt-0">
        <PolicyResourceSection scope="app" hideCreateButton setCreateSetOpen={setCreateSetOpen} />
      </TabsContent>
      <TabsContent value="knowledge" className="mt-0">
        <PolicyResourceSection scope="knowledge" hideCreateButton setCreateSetOpen={setCreateSetOpen} />
      </TabsContent>
      <TabsContent value="agent" className="mt-0">
        <PolicyResourceSection scope="agent" hideCreateButton setCreateSetOpen={setCreateSetOpen} />
      </TabsContent>
      <CreateAccessPolicySetDialog
        open={createSetOpen}
        onOpenChange={setCreateSetOpen}
        scope={activeTab}
        mode="create"
        onConfirm={() => {
          setCreateSetOpen(false)
          toast.success(t('accessPolicy.message.created', { ns: 'rbac' }))
        }}
      />
    </Tabs>
  )
}
