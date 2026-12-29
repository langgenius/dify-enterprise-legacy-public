'use client'

import { useCallback, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useForm } from '@tanstack/react-form'
import { z } from 'zod'
import { CheckIcon, ChevronDown, ExternalLink, Minus, Search, X } from 'lucide-react'
import * as CheckboxPrimitive from '@radix-ui/react-checkbox'
import {
  Dialog,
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
import type { AccessPolicyScope } from '@/services/access-policy'
import { accessPolicyResourceTypeMap, useAccessPolicyPermissionCatalog, useCreateAccessPolicyTemplate, useUpdateAccessPolicyTemplate } from '@/services/access-policy'
import type { AccessPolicyTemplate, PermissionCatalogGroup, PermissionCatalogItem } from '@/types/rbac'
import { toast } from 'sonner'
import { useI18N } from '@/context/i18n'
import { getDocLanguage } from '@/i18n/languages'
import { getPermissionLabel } from '../permission-labels'

type AccessPolicySetMode = 'create' | 'edit'

type AccessPolicySetInitialValue = {
  id?: string
  isBuiltin?: boolean
  name?: string
  description?: string
  permissionKeys?: string[]
}

type CreateAccessPolicySetDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  scope: AccessPolicyScope
  mode?: AccessPolicySetMode
  initialValue?: AccessPolicySetInitialValue
  onConfirm?: (payload: {
    name: string;
    description: string;
    permissionKeys: string[]
  }) => void
}

type CreateAccessPolicySetDialogFormProps = {
  scope: AccessPolicyScope
  mode: AccessPolicySetMode
  initialValue?: AccessPolicySetInitialValue
  onConfirm?: (payload: {
    name: string;
    description: string;
    permissionKeys: string[]
  }) => void
  onClose: () => void
}

function TriStateBox(props: {
  'checked': boolean | 'indeterminate'
  'onCheckedChange': (c: boolean) => void
  'className'?: string
  'aria-label'?: string
  'disabled'?: boolean
  'onClick'?: (e: React.MouseEvent) => void
}) {
  const { checked, onCheckedChange, className, 'aria-label': ariaLabel, onClick, disabled } = props
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      checked={checked}
      disabled={disabled}
      onClick={onClick}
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

type DisplayPermissionCatalogGroup = Omit<PermissionCatalogGroup, 'permissions'> & {
  displayName: string
  permissions: (PermissionCatalogItem & { displayName: string })[]
}

function localizeGroups(
  groups: PermissionCatalogGroup[],
  scope: AccessPolicyScope,
  t: ReturnType<typeof useTranslation>['t'],
): DisplayPermissionCatalogGroup[] {
  const resourceType = accessPolicyResourceTypeMap[scope]
  return groups.map((group) => {
    const groupKey = group.groupKey ?? ''
    const groupName = group.groupName ?? groupKey
    const isResourceGroup = groupKey === resourceType || groupKey === `${resourceType}_acl`

    return {
      ...group,
      displayName: isResourceGroup
        ? t(`accessPolicy.permissionSet.${scope}.groupName`, {
          ns: 'rbac',
          defaultValue: groupName,
        })
        : groupName,
      permissions: (group.permissions ?? []).map(permission => ({
        ...permission,
        displayName: getPermissionLabel(t, permission.key ?? '', permission.name),
      })),
    }
  })
}

function filterGroups(groups: DisplayPermissionCatalogGroup[], keyword: string) {
  if (!keyword)
    return groups

  return groups.flatMap((group) => {
    if (group.displayName.toLowerCase().includes(keyword))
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

function CreateAccessPolicySetDialogForm({
  scope,
  mode,
  initialValue,
  onConfirm,
  onClose,
}: CreateAccessPolicySetDialogFormProps) {
  const { t } = useTranslation()
  const { locale } = useI18N()
  const formId = useId()
  const docLanguage = getDocLanguage(locale)
  const nameRequiredError = t('accessPolicy.permissionSet.fields.nameRequired', { ns: 'rbac' })
  const permissionsRequiredError = t('accessPolicy.permissionSet.fields.permissionsRequired', { ns: 'rbac' })
  const searchPermissionsLabel = t('accessPolicy.permissionSet.searchPlaceholder', { ns: 'rbac' })
  const { mutateAsync: createAccessPolicy, isPending: isCreating } = useCreateAccessPolicyTemplate()
  const { mutateAsync: updateAccessPolicy, isPending: isUpdating } = useUpdateAccessPolicyTemplate()
  const { data, isLoading, isError } = useAccessPolicyPermissionCatalog(scope)

  const groups = useMemo<PermissionCatalogGroup[]>(() => data?.groups ?? [], [data])
  const displayGroups = useMemo(() => localizeGroups(groups, scope, t), [groups, scope, t])
  const allPermissions = useMemo(() => displayGroups.flatMap(group => group.permissions), [displayGroups])

  const initialName = initialValue?.name ?? ''
  const initialDescription = initialValue?.description ?? ''
  const initialPermissionKeys = initialValue?.permissionKeys ?? []
  const isBuiltinEditMode = mode === 'edit' && initialValue?.isBuiltin === true
  const isNameReadonly = isBuiltinEditMode
  const isDescriptionReadonly = isBuiltinEditMode
  const isPermissionReadonly = isBuiltinEditMode

  const [selected, setSelected] = useState<Set<string>>(
    () => new Set(initialPermissionKeys),
  )
  const [popoverOpen, setPopoverOpen] = useState(true)
  const [search, setSearch] = useState('')
  const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(() => new Set())
  const [permissionValidationAttempted, setPermissionValidationAttempted] = useState(false)

  const formSchema = z.object({
    name: z.string().min(1, { error: nameRequiredError }),
    description: z.string(),
  })

  const form = useForm({
    validators: { onChange: formSchema },
    defaultValues: {
      name: initialName,
      description: initialDescription,
    },
    onSubmit: async ({ value }) => {
      if (selected.size === 0) {
        setPermissionValidationAttempted(true)
        return
      }

      try {
        const payload = {
          name: isBuiltinEditMode ? initialName : value.name,
          description: isBuiltinEditMode ? initialDescription : value.description,
          permissionKeys: isBuiltinEditMode ? initialPermissionKeys : [...selected],
        }
        let result: AccessPolicyTemplate | undefined
        if (mode === 'edit') {
          if (!initialValue?.id)
            return
          result = await updateAccessPolicy({
            id: initialValue.id,
            name: payload.name,
            description: payload.description,
            permissionKeys: payload.permissionKeys,
          })
        }
        else {
          result = await createAccessPolicy({
            resourceType: accessPolicyResourceTypeMap[scope],
            name: payload.name,
            description: payload.description,
            permissionKeys: payload.permissionKeys,
          })
        }
        onConfirm?.({
          name: result?.name ?? payload.name,
          description: result?.description ?? payload.description,
          permissionKeys: result?.permissionKeys ?? payload.permissionKeys,
        })
        onClose()
      }
      catch (error) {
        if ((error as { code?: string })?.code === 'unauthorized')
          toast.error(t('detailRole.noPermission', { ns: 'rbac' }))
      }
    },
  })

  const toggleLeafByKey = useCallback((key: string) => {
    setSelected((prev) => {
      const n = new Set(prev)
      if (n.has(key))
        n.delete(key)
      else
        n.add(key)
      return n
    })
  }, [setSelected])

  const removeSelected = useCallback((key: string) => {
    setSelected((prev) => {
      const n = new Set(prev)
      n.delete(key)
      return n
    })
  }, [setSelected])

  const groupChildKeys = useCallback(
    (groupKey: string): string[] => {
      const g = groups.find(x => x.groupKey === groupKey)
      if (!g)
        return []
      return (g.permissions ?? []).map(p => p.key ?? '').filter(Boolean)
    },
    [groups],
  )

  const groupState = useCallback(
    (groupKey: string): { checked: boolean | 'indeterminate' } => {
      const ids = groupChildKeys(groupKey)
      if (ids.length === 0)
        return { checked: false }
      const count = ids.filter(i => selected.has(i)).length
      if (count === 0)
        return { checked: false }
      if (count === ids.length)
        return { checked: true }
      return { checked: 'indeterminate' }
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

  const toggleCollapse = useCallback((groupKey: string) => {
    setCollapsedGroups((prev) => {
      const n = new Set(prev)
      if (n.has(groupKey))
        n.delete(groupKey)
      else
        n.add(groupKey)
      return n
    })
  }, [setCollapsedGroups])

  const q = search.trim().toLowerCase()
  const filteredGroups = useMemo(() => filterGroups(displayGroups, q), [displayGroups, q])

  const selectedTags = useMemo(() => {
    return Array.from(selected, key => ({
      key,
      label: allPermissions.find(permission => permission.key === key)?.displayName ?? getPermissionLabel(t, key),
    }))
  }, [allPermissions, selected, t])
  const isPermissionInvalid = permissionValidationAttempted && selected.size === 0

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        form.handleSubmit()
      }}
      className="flex min-h-0 flex-1 flex-col"
    >
      <div className="flex-1 space-y-5 overflow-y-auto px-6 py-4">
        <FieldGroup>
          <form.Field
            name="name"
            children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return (
                <Field data-invalid={isInvalid}>
                  <FieldContent>
                    <FieldLabel htmlFor={`${formId}-name`}>
                      {t('accessPolicy.permissionSet.fields.name', {
                        ns: 'rbac',
                      })}
                      <span className="ml-0.5 text-destructive">*</span>
                    </FieldLabel>
                    <Input
                      id={`${formId}-name`}
                      className="bg-muted/50"
                      placeholder={t('accessPolicy.permissionSet.fields.namePlaceholder', {
                        ns: 'rbac',
                      })}
                      value={field.state.value}
                      onChange={e => field.handleChange(e.target.value)}
                      disabled={isNameReadonly}
                    />
                  </FieldContent>
                  {isInvalid && <FieldError errors={field.state.meta.errors}>{nameRequiredError}</FieldError>}
                </Field>
              )
            }}
          />
          <form.Field
            name="description"
            children={field => (
              <Field>
                <FieldContent>
                  <FieldLabel htmlFor={`${formId}-description`}>
                    {t('accessPolicy.permissionSet.fields.description', {
                      ns: 'rbac',
                    })}
                  </FieldLabel>
                  <Textarea
                    id={`${formId}-description`}
                    className="min-h-[80px] resize-y bg-muted/50"
                    placeholder={t('accessPolicy.permissionSet.fields.descriptionPlaceholder', {
                      ns: 'rbac',
                    })}
                    value={field.state.value}
                    disabled={isDescriptionReadonly}
                    onChange={e => field.handleChange(e.target.value)}
                  />
                </FieldContent>
              </Field>
            )}
          />
        </FieldGroup>

        <div
          className="space-y-2"
          role="group"
          aria-invalid={isPermissionInvalid}
          aria-labelledby={`${formId}-permissions-label`}
          aria-describedby={isPermissionInvalid ? `${formId}-permissions-error` : undefined}
        >
          <div
            id={`${formId}-permissions-label`}
            className={cn('text-sm font-medium', isPermissionInvalid && 'text-destructive')}
          >
            {t('accessPolicy.permissionSet.fields.permissions', { ns: 'rbac' })}
            <span aria-hidden className="ml-0.5 text-destructive">*</span>
          </div>
          <div className="space-y-2">
            {selectedTags.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {selectedTags.map(tag => (
                  <span
                    key={tag.key}
                    className="inline-flex h-6 max-w-full items-center gap-1 rounded bg-primary/10 px-2 text-xs text-primary"
                  >
                    <span className="truncate">{tag.label}</span>
                    <button
                      type="button"
                      onClick={() => removeSelected(tag.key)}
                      className="inline-flex size-4 shrink-0 items-center justify-center rounded-sm hover:bg-primary/20"
                      aria-label={t('accessPolicy.permissionSet.removePermission', { ns: 'rbac' })}
                      disabled={isPermissionReadonly}
                    >
                      <X className="size-3" strokeWidth={2} />
                    </button>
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
                className="h-9 bg-muted/40 pr-9 pl-8 text-sm"
              />
              <button
                type="button"
                onClick={() => setPopoverOpen(v => !v)}
                className="absolute top-1/2 right-3 inline-flex size-4 -translate-y-1/2 items-center justify-center text-muted-foreground hover:text-foreground"
                aria-label={t('accessPolicy.permissionSet.fields.permissions', { ns: 'rbac' })}
                aria-expanded={popoverOpen}
              >
                <ChevronDown className={cn('size-4 transition-transform', !popoverOpen && '-rotate-90')} />
              </button>
            </div>
            {popoverOpen && (
              <div className="max-h-72 overflow-y-auto rounded-md border border-slate-200/80 py-1 shadow-sm">
                {isLoading
                  ? (
                    <p className="px-3 py-6 text-center text-sm text-muted-foreground">
                      {t('accessPolicy.permissionSet.loading', { ns: 'rbac' })}
                    </p>
                  )
                  : isError
                    ? (
                      <p className="px-3 py-6 text-center text-sm text-destructive">
                        {t('accessPolicy.permissionSet.loadFailed', { ns: 'rbac' })}
                      </p>
                    )
                    : filteredGroups.length === 0
                      ? (
                        <p className="px-3 py-6 text-center text-sm text-muted-foreground">
                          {t('accessPolicy.permissionSet.searchEmpty', { ns: 'rbac' })}
                        </p>
                      )
                      : (
                        filteredGroups.map((g) => {
                          const groupKey = g.groupKey ?? ''
                          const collapsed = collapsedGroups.has(groupKey)
                          const state = groupState(groupKey)
                          return (
                            <div key={groupKey} className="select-none">
                              <div
                                className="flex items-center gap-2 px-3 py-1.5 hover:bg-muted/50"
                              >
                                <TriStateBox
                                  checked={state.checked}
                                  onCheckedChange={on => toggleGroup(groupKey, on)}
                                  aria-label={g.displayName}
                                  disabled={isPermissionReadonly}
                                  className={isPermissionReadonly ? 'pointer-events-none opacity-60' : undefined}
                                />
                                <span className="flex-1 text-sm font-medium">
                                  {g.displayName}
                                </span>
                                <button
                                  type="button"
                                  onClick={() => toggleCollapse(groupKey)}
                                  className="inline-flex size-4 items-center justify-center text-muted-foreground hover:text-foreground"
                                  aria-label={g.displayName}
                                >
                                  <ChevronDown className={cn('size-4 transition-transform', collapsed && '-rotate-90')} />
                                </button>
                              </div>
                              {!collapsed
                                && g.permissions.map((p) => {
                                  const key = p.key ?? ''
                                  if (!key)
                                    return null
                                  const isOn = selected.has(key)
                                  return (
                                    <label
                                      key={key}
                                      className={cn(
                                        'flex cursor-pointer items-center gap-2 py-1.5 pr-3 pl-9 hover:bg-muted/50',
                                        isOn && 'bg-primary/5',
                                        isPermissionReadonly && 'cursor-default',
                                      )}
                                    >
                                      <Checkbox
                                        checked={isOn}
                                        onCheckedChange={() => toggleLeafByKey(key)}
                                        disabled={isPermissionReadonly}
                                      />
                                      <span className="text-sm">{p.displayName}</span>
                                    </label>
                                  )
                                })}
                            </div>
                          )
                        })
                      )}
              </div>
            )}
          </div>
          {isPermissionInvalid && (
            <FieldError id={`${formId}-permissions-error`}>
              {permissionsRequiredError}
            </FieldError>
          )}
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
            {t('accessPolicy.permissionSet.learnMore', { ns: 'rbac' })}
            <ExternalLink className="size-3.5 shrink-0" />
          </a>
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button
              type="button"
              variant="secondary"
              onClick={onClose}
            >
              {t('createRole.cancel', { ns: 'rbac' })}
            </Button>
            <form.Subscribe
              selector={s => [s.canSubmit, s.isSubmitting]}
              children={([canSubmit, isSubmitting]) => (
                <Button disabled={!canSubmit || isSubmitting || isCreating || isUpdating} type="submit">
                  {t('createRole.submit', { ns: 'rbac' })}
                </Button>
              )}
            />
          </div>
        </div>
      </div>
    </form>
  )
}

export function CreateAccessPolicySetDialog({
  open,
  onOpenChange,
  scope,
  mode = 'create',
  initialValue,
  onConfirm,
}: CreateAccessPolicySetDialogProps) {
  const { t } = useTranslation()

  const formKey = [
    mode,
    scope,
    initialValue?.id ?? 'create',
    initialValue?.name ?? '',
    initialValue?.description ?? '',
    (initialValue?.permissionKeys ?? []).join('|'),
  ].join(':')

  const handleOpenChange = useCallback((next: boolean) => {
    onOpenChange(next)
  }, [onOpenChange])

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        className="flex max-h-[90vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[560px]"
        showCloseButton
      >
        <div className="p-6 pr-14 pb-4">
          <DialogHeader className="gap-2 text-left">
            <DialogTitle>
              {t(`accessPolicy.permissionSet.${scope}.${mode}DialogTitle`, { ns: 'rbac' })}
            </DialogTitle>
            <DialogDescription>
              {t(`accessPolicy.permissionSet.${scope}.${mode}DialogDescription`, { ns: 'rbac' })}
            </DialogDescription>
          </DialogHeader>
        </div>
        <div className="border-b" />
        {open && (
          <CreateAccessPolicySetDialogForm
            key={formKey}
            scope={scope}
            mode={mode}
            initialValue={initialValue}
            onConfirm={onConfirm}
            onClose={() => onOpenChange(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
