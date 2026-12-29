'use client'

import { useCallback, useId, useMemo, useState } from 'react'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import * as CheckboxPrimitive from '@radix-ui/react-checkbox'
import { z } from 'zod'
import { CheckIcon, ChevronDown, ExternalLink, Minus, Plus, Search, X } from 'lucide-react'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { cn } from '@/lib/utils'
import { useCreateRole, useCreateRoleTemplate, useGetRole, useGetRoleTemplate, useRolePermissionCatalog, useUpdateRole, useUpdateRoleTemplate } from '@/services/rbac'
import type { PermissionCatalogGroup, PermissionCatalogItem, Role } from '@/types/rbac'
import { toast } from 'sonner'
import { getAccessControlTemplateLanguage, getDocLanguage } from '@/i18n/languages'
import { useI18N } from '@/context/i18n'
import { getPermissionLabel } from '../permission-labels'

type DisplayPermissionCatalogGroup = Omit<PermissionCatalogGroup, 'permissions'> & {
  displayName: string
  description: string
  permissions: (PermissionCatalogItem & { displayName: string })[]
}

const rolePermissionGroupI18nKeyMap: Record<string, string> = {
  workspace: 'workspace',
  app: 'application',
  dataset: 'knowledge',
  tool_mcp: 'toolsMcp',
  plugin: 'plugins',
  credential: 'credential',
}

function isVisibleRolePermission(key?: string) {
  return !!key && !key.startsWith('ip_policy.')
}

function localizeGroup(group: PermissionCatalogGroup, t: ReturnType<typeof useTranslation>['t']): DisplayPermissionCatalogGroup {
  const groupKey = group.groupKey ?? ''
  const groupI18nKey = rolePermissionGroupI18nKeyMap[groupKey] ?? groupKey
  return {
    ...group,
    displayName: t(`createRole.tree.${groupI18nKey}.title`, {
      ns: 'rbac',
      defaultValue: group.groupName ?? groupKey,
    }),
    description: t(`createRole.tree.${groupI18nKey}.description`, {
      ns: 'rbac',
      defaultValue: group.description ?? '',
    }),
    permissions: (group.permissions ?? [])
      .filter(permission => isVisibleRolePermission(permission.key))
      .map(permission => ({
        ...permission,
        displayName: getPermissionLabel(t, permission.key ?? '', permission.name),
      })),
  }
}

function filterGroups(groups: DisplayPermissionCatalogGroup[], keyword: string) {
  if (!keyword)
    return groups

  return groups.flatMap((group) => {
    const groupMatched = group.displayName.toLowerCase().includes(keyword)
      || group.description.toLowerCase().includes(keyword)

    if (groupMatched)
      return [group]

    const permissions = group.permissions.filter(permission => permission.displayName.toLowerCase().includes(keyword))
    if (permissions.length === 0)
      return []

    return [{
      ...group,
      permissions,
    }]
  })
}

function TriStateBox(props: {
  'checked': boolean | 'indeterminate'
  'onCheckedChange': (c: boolean) => void
  'className'?: string
  'aria-label'?: string
  'disabled'?: boolean
}) {
  const { checked, onCheckedChange, className, 'aria-label': ariaLabel, disabled } = props
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      checked={checked}
      disabled={disabled}
      onCheckedChange={v => onCheckedChange(v === true)}
      className={cn(
        'peer size-4 shrink-0 rounded-[4px] border border-input shadow-xs transition-shadow outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 data-[state=checked]:border-primary data-[state=checked]:bg-primary data-[state=checked]:text-primary-foreground data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary data-[state=indeterminate]:text-primary-foreground dark:bg-input/30 dark:data-[state=checked]:bg-primary',
        className,
      )}
      aria-label={ariaLabel}
    >
      <CheckboxPrimitive.Indicator
        data-slot="checkbox-indicator"
        className="grid place-content-center text-current transition-none"
      >
        {checked === 'indeterminate'
          ? <Minus className="size-3" strokeWidth={2.5} />
          : checked === true
            ? <CheckIcon className="size-3.5" />
            : null}
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  )
}

type CreateRoleDialogProps = {
  open?: boolean
  onOpenChange?: (open: boolean) => void
  workspaceId?: string
  templateMode?: boolean
  mode?: 'create' | 'detail'
  initialRole?: Role | null
}

type CreateRoleDialogFormProps = {
  workspaceId?: string
  templateMode: boolean
  isDetailMode: boolean
  currentRole: Role | null
  isReadonlyDetail: boolean
  onClose: () => void
}

function CreateRoleDialogForm({ workspaceId, templateMode, isDetailMode, currentRole, isReadonlyDetail, onClose }: CreateRoleDialogFormProps) {
  const { t } = useTranslation()
  const { locale } = useI18N()
  const formId = useId()
  const docLanguage = getDocLanguage(locale)
  const isBuiltinDetail = isReadonlyDetail
  const nameRequiredError = t('createRole.nameRequired', { ns: 'rbac' })
  const searchPermissionsLabel = t('accessPolicy.permissionSet.searchPlaceholder', { ns: 'rbac' })
  const builtinRoleKey = currentRole?.roleKey
  const builtinDescription = currentRole?.isBuiltin === true && builtinRoleKey
    ? t(`presetRoles.${builtinRoleKey}.description`, {
      ns: 'rbac',
      defaultValue: '',
    })
    : ''
  const currentPermissionKeys = currentRole?.permissionKeys ?? currentRole?.permissions ?? []
  const [selected, setSelected] = useState<Set<string>>(() => new Set(currentPermissionKeys))
  const [search, setSearch] = useState('')
  const [permissionsExpanded, setPermissionsExpanded] = useState(true)
  const { mutateAsync: createRole, isPending: isCreating } = useCreateRole()
  const { mutateAsync: createRoleTemplate, isPending: isCreatingTemplate } = useCreateRoleTemplate()
  const { mutateAsync: updateRole, isPending: isUpdating } = useUpdateRole()
  const { mutateAsync: updateRoleTemplate, isPending: isUpdatingTemplate } = useUpdateRoleTemplate()
  const { data: permissionCatalog, isLoading: isPermissionCatalogLoading, isError: isPermissionCatalogError } = useRolePermissionCatalog()
  const displayGroups = useMemo(() => (permissionCatalog?.groups ?? [])
    .map(group => localizeGroup(group, t))
    .filter(group => group.permissions.length > 0), [permissionCatalog, t])
  const allPermissions = useMemo(() => displayGroups.flatMap(group => group.permissions), [displayGroups])

  const formSchema = z.object({
    name: z.string().min(1, { error: nameRequiredError }),
    description: z.string(),
  })

  const roleForm = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      name: currentRole?.name ?? '',
      description: currentRole?.description ?? '',
    },
    onSubmit: async ({ value }) => {
      try {
        const submittedDescription = isBuiltinDetail ? currentRole?.description ?? '' : value.description
        if (isDetailMode) {
          if (templateMode) {
            await updateRoleTemplate({
              id: currentRole?.id,
              type: currentRole?.type,
              roleKey: undefined,
              name: value.name,
              description: submittedDescription,
              permissionKeys: Array.from(selected),
            })
          }
          else {
            await updateRole({
              id: currentRole?.id,
              type: currentRole?.type,
              roleKey: undefined,
              name: value.name,
              description: submittedDescription,
              permissionKeys: Array.from(selected),
            })
          }
          toast.success(t('detailRole.success', { ns: 'rbac' }))
        }
        else {
          if (templateMode) {
            await createRoleTemplate({
              type: 'workspace',
              roleKey: undefined,
              name: value.name,
              description: submittedDescription,
              permissionKeys: Array.from(selected),
            })
          }
          else {
            await createRole({
              type: 'workspace',
              roleKey: undefined,
              name: value.name,
              description: submittedDescription,
              permissionKeys: Array.from(selected),
              workspaceId,
            })
          }
          toast.success(t('createRole.success', { ns: 'rbac' }))
        }
        onClose()
      }
      catch (error) {
        if ((error as { code?: string })?.code === 'unauthorized')
          toast.error(t(isDetailMode ? 'detailRole.noPermission' : 'createRole.noPermission', { ns: 'rbac' }))
        console.error(isDetailMode ? 'Failed to update role:' : 'Failed to create role:', error)
      }
    },
  })

  const leafSelected = useCallback(
    (id: string) => selected.has(id),
    [selected],
  )

  const toggleLeaf = useCallback((id: string, on: boolean) => {
    setSelected((prev) => {
      const n = new Set(prev)
      if (on)
        n.add(id)
      else
        n.delete(id)
      return n
    })
  }, [setSelected])

  const removeSelected = useCallback((id: string) => {
    setSelected((prev) => {
      const n = new Set(prev)
      n.delete(id)
      return n
    })
  }, [setSelected])

  const groupChildKeys = useCallback(
    (groupKey: string) => {
      const group = displayGroups.find(item => item.groupKey === groupKey)
      if (!group)
        return []
      return group.permissions.map(permission => permission.key ?? '').filter(Boolean)
    },
    [displayGroups],
  )

  const groupState = useCallback(
    (groupKey: string) => {
      const ids = groupChildKeys(groupKey)
      const count = ids.filter(id => selected.has(id)).length
      if (count === 0) {
        return {
          checked: false as const,
          indeterminate: false,
        }
      }
      if (count === ids.length) {
        return {
          checked: true as const,
          indeterminate: false,
        }
      }
      return {
        checked: false as const,
        indeterminate: true as const,
      }
    },
    [groupChildKeys, selected],
  )

  const toggleGroup = useCallback(
    (groupKey: string, on: boolean) => {
      const ids = groupChildKeys(groupKey)
      setSelected((prev) => {
        const n = new Set(prev)
        for (const id of ids) {
          if (on)
            n.add(id)
          else
            n.delete(id)
        }
        return n
      })
    },
    [groupChildKeys, setSelected],
  )

  const selectedTags = useMemo(() => {
    return [...selected].filter(isVisibleRolePermission).map(key => ({
      id: key,
      label: allPermissions.find(permission => permission.key === key)?.displayName ?? getPermissionLabel(t, key),
    }))
  }, [allPermissions, selected, t])

  const filteredPermissionTree = useMemo(() => {
    return filterGroups(displayGroups, search.trim().toLowerCase())
  }, [displayGroups, search])

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        roleForm.handleSubmit()
      }}
      className="flex min-h-0 flex-1 flex-col"
    >
      <div className="flex-1 space-y-4 overflow-y-auto px-6 py-4">
        <FieldGroup>
          <roleForm.Field
            name="name"
            children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return (
                <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <FieldLabel htmlFor={`${formId}-name`}>{t('createRole.name', { ns: 'rbac' })}</FieldLabel>
                    <Input
                      id={`${formId}-name`}
                      className="border-none bg-[rgb(241,243,246)]"
                      placeholder={t('createRole.namePlaceholder', { ns: 'rbac' })}
                      value={field.state.value}
                      disabled={isBuiltinDetail}
                      onChange={e => field.handleChange(e.target.value)}
                    />
                  </FieldContent>
                  {isInvalid && <FieldError errors={field.state.meta.errors}>{nameRequiredError}</FieldError>}
                </Field>
              )
            }}
          />
          <roleForm.Field
            name="description"
            children={(field) => {
              return (
                <Field>
                  <FieldContent>
                    <FieldLabel htmlFor={`${formId}-description`}>{t('createRole.roleDescription', { ns: 'rbac' })}</FieldLabel>
                    <Textarea
                      id={`${formId}-description`}
                      className="min-h-20 resize-y border-none bg-[rgb(241,243,246)]"
                      placeholder={isBuiltinDetail ? builtinDescription : t('createRole.roleDescriptionPlaceholder', { ns: 'rbac' })}
                      value={field.state.value}
                      disabled={isBuiltinDetail}
                      onChange={e => field.handleChange(e.target.value)}
                    />
                  </FieldContent>
                </Field>
              )
            }}
          />
        </FieldGroup>
        <div>
          <div className="mb-2 text-sm font-medium">
            {t('createRole.permissions', { ns: 'rbac' })}
          </div>
          <div className="space-y-1">
            {selectedTags.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {selectedTags.map(tag => (
                  <span
                    key={tag.id}
                    className="inline-flex h-6 max-w-full items-center gap-1 rounded bg-primary/10 px-2 text-xs text-primary"
                  >
                    <span className="truncate">{tag.label}</span>
                    {!isBuiltinDetail && (
                      <button
                        type="button"
                        onClick={() => removeSelected(tag.id)}
                        className="inline-flex size-4 shrink-0 items-center justify-center rounded-sm hover:bg-primary/20"
                        aria-label={tag.label}
                      >
                        <X className="size-3" strokeWidth={2} />
                      </button>
                    )}
                  </span>
                ))}
              </div>
            )}
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={e => setSearch(e.target.value)}
                aria-label={searchPermissionsLabel}
                placeholder={searchPermissionsLabel}
                className="h-9 border-none bg-[rgb(241,243,246)] pr-9 pl-8 text-sm"
              />
              <button
                type="button"
                onClick={() => setPermissionsExpanded(v => !v)}
                className="absolute top-1/2 right-3 inline-flex size-4 -translate-y-1/2 items-center justify-center text-muted-foreground hover:text-foreground"
                aria-label={t('createRole.permissions', { ns: 'rbac' })}
              >
                <ChevronDown className={cn('size-4 transition-transform', !permissionsExpanded && '-rotate-90')} />
              </button>
            </div>
            {permissionsExpanded && (
              <div className="space-y-4 rounded-md border border-border/50 bg-muted/20 p-4 shadow-sm">
                {isPermissionCatalogLoading && (
                  <div className="py-4 text-center text-sm text-muted-foreground">
                    {t('accessPolicy.permissionSet.loading', { ns: 'rbac' })}
                  </div>
                )}
                {!isPermissionCatalogLoading && isPermissionCatalogError && (
                  <div className="py-4 text-center text-sm text-destructive">
                    {t('accessPolicy.permissionSet.loadFailed', { ns: 'rbac' })}
                  </div>
                )}
                {!isPermissionCatalogLoading && !isPermissionCatalogError && filteredPermissionTree.length === 0 && (
                  <div className="py-4 text-center text-sm text-muted-foreground">
                    {t('accessPolicy.permissionSet.searchEmpty', { ns: 'rbac' })}
                  </div>
                )}
                {!isPermissionCatalogLoading && !isPermissionCatalogError && filteredPermissionTree.map((group) => {
                  const groupKey = group.groupKey ?? ''
                  if (!groupKey)
                    return null
                  const g = groupState(groupKey)
                  const tri = g.indeterminate ? 'indeterminate' : g.checked
                  return (
                    <div key={groupKey} className="space-y-2">
                      <div className="flex gap-2">
                        <div className="pt-0.5">
                          <TriStateBox
                            checked={tri}
                            disabled={isBuiltinDetail}
                            onCheckedChange={on => toggleGroup(groupKey, on)}
                            aria-label={group.displayName}
                          />
                        </div>
                        <div className="min-w-0 flex-1 space-y-1 text-gray-600">
                          <div className="text-xs font-medium">
                            {group.displayName}
                          </div>
                          <p className="text-xs leading-relaxed text-muted-foreground">
                            {group.description}
                          </p>
                        </div>
                      </div>
                      <ul className="ml-6 space-y-2">
                        {group.permissions.map((item) => {
                          if (!item.key)
                            return null
                          return (
                            <li key={item.key} className="flex items-start gap-2">
                              <Checkbox
                                className="mt-0.5"
                                checked={leafSelected(item.key)}
                                disabled={isBuiltinDetail}
                                onCheckedChange={(v) => {
                                  toggleLeaf(item.key!, v === true)
                                }}
                                aria-label={item.displayName}
                              />
                              <span className="text-xs leading-tight text-gray-700">
                                {item.displayName}
                              </span>
                            </li>
                          )
                        })}
                      </ul>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </div>
      <div className="px-6 py-4">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <a
            href={`https://enterprise-docs.dify.ai/${docLanguage}/use/workspace/permission-reference`}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 text-sm text-blue-600 hover:underline"
          >
            {t('createRole.learnMore', { ns: 'rbac' })}
            <ExternalLink className="size-3.5 shrink-0" />
          </a>
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <DialogClose asChild>
              <Button variant="secondary">
                {t('createRole.cancel', { ns: 'rbac' })}
              </Button>
            </DialogClose>
            <roleForm.Subscribe
              selector={s => [s.canSubmit, s.isSubmitting]}
              children={([canSubmit, isSubmitting]) => (
                <Button disabled={!canSubmit || isSubmitting || isCreating || isCreatingTemplate || isUpdating || isUpdatingTemplate} type="submit">
                  {t(isDetailMode ? 'save' : 'createRole.submit', { ns: isDetailMode ? 'common' : 'rbac' })}
                </Button>
              )}
            />
          </div>
        </div>
      </div>
    </form>
  )
}

export function CreateRoleDialog({ open: controlledOpen, onOpenChange: controlledOnOpenChange, workspaceId, templateMode = false, mode = 'create', initialRole }: CreateRoleDialogProps = {}) {
  const { t } = useTranslation()
  const [internalOpen, setInternalOpen] = useState(false)
  const isDetailMode = mode === 'detail'
  const { locale } = useI18N()
  const language = useMemo(() => getAccessControlTemplateLanguage(locale), [locale])
  const { data: roleDetail } = useGetRole(!templateMode && isDetailMode ? initialRole?.id : undefined, language)
  const { data: roleTemplateDetail } = useGetRoleTemplate(templateMode && isDetailMode ? initialRole?.id : undefined, language)

  const open = controlledOpen !== undefined ? controlledOpen : internalOpen
  const setOpen = controlledOnOpenChange !== undefined ? controlledOnOpenChange : setInternalOpen
  const currentRole = (templateMode ? roleTemplateDetail?.role : roleDetail?.role) ?? initialRole ?? null
  const currentPermissionKeys = currentRole?.permissionKeys ?? currentRole?.permissions ?? []
  const isReadonlyDetail = isDetailMode && currentRole?.isBuiltin === true
  const formKey = [
    mode,
    templateMode ? 'template' : 'role',
    currentRole?.id ?? 'create',
    currentRole?.name ?? '',
    currentRole?.description ?? '',
    currentPermissionKeys.join('|'),
  ].join(':')

  const handleOpenChange = useCallback((next: boolean) => {
    setOpen(next)
  }, [setOpen])

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="flex max-h-[90vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[560px]">
        <div className="p-6 pr-14 pb-4">
          <DialogHeader className="gap-2 text-left">
            <DialogTitle>{t(isDetailMode ? 'detailRole.title' : 'createRole.title', { ns: 'rbac' })}</DialogTitle>
            <DialogDescription>{t(isDetailMode ? 'detailRole.description' : 'createRole.description', { ns: 'rbac' })}</DialogDescription>
          </DialogHeader>
        </div>
        <div className="px-6">
          <div className="border-b" />
        </div>
        {open && (
          <CreateRoleDialogForm
            key={formKey}
            workspaceId={workspaceId}
            templateMode={templateMode}
            isDetailMode={isDetailMode}
            currentRole={currentRole}
            isReadonlyDetail={isReadonlyDetail}
            onClose={() => setOpen(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

export function CreateRoleDialogButton({ onClick }: { onClick: () => void }) {
  const { t } = useTranslation()
  return (
    <Button variant="outline" className="gap-0.5 border-gray-300 text-sm font-normal text-blue-600" onClick={onClick}>
      <Plus className="h-4 w-4" strokeWidth={2.5} />
      {t('createRole.title', { ns: 'rbac' })}
    </Button>
  )
}
