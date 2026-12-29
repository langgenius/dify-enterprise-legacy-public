'use client'
import type { FC } from 'react'
import React, { useMemo } from 'react'
import { useEffect } from 'react'
import { useForm } from '@tanstack/react-form'
import { toast } from 'sonner'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useJoinWorkspace } from '@/services/workspaces'
import { useRoles } from '@/services/rbac'
import { Input } from '@/components/ui/input'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

import { Button } from '@/components/ui/button'
import { useWorkspaceStore } from './store'
import { Field, FieldContent, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { isRBACDisabled } from '@/config'
import { useI18N } from '@/context/i18n'
import { getAccessControlTemplateLanguage } from '@/i18n/languages'
import { OWNER_ROLE_TAG } from '@/types/rbac'

type AddMemberDialogProps = {
  open: boolean
  setOpen: (open: boolean) => void
}

type JoinRoleOption = {
  id: string
  label: string
  role?: string
  rbacRole?: string
}

const legacyJoinRoles = new Map([
  ['normal', 'join.roleNormal'],
  ['editor', 'join.roleEditor'],
  ['admin', 'join.roleAdmin'],
])

const JoinMemberDialog: FC<AddMemberDialogProps> = ({
  open,
  setOpen,
}) => {
  const { t } = useTranslation()
  const { locale } = useI18N()
  const language = useMemo(() => getAccessControlTemplateLanguage(locale), [locale])
  const { workspace } = useWorkspaceStore()
  const { mutateAsync: joinWorkspace } = useJoinWorkspace()
  const rbacDisabled = isRBACDisabled()
  const { data: roles } = useRoles({
    pageNumber: 1,
    resultsPerPage: 100,
    reverse: false,
    workspaceId: workspace?.id,
    includeOwner: false,
    language,
  }, open && Boolean(workspace?.id) && !rbacDisabled)

  const formSchema = z.object({
    email: z.email(t('add.emailInvalid', { ns: 'workspace' })),
    workspaceId: z.string().min(1, t('join.idRequired', { ns: 'workspace' })),
    workspaceName: z
      .string()
      .min(1, t('join.nameRequired', { ns: 'workspace' })),
    role: z.string().min(1, t('join.rolePlaceholder', { ns: 'workspace' })),
  })

  const roleOptions = useMemo<JoinRoleOption[]>(() => {
    if (rbacDisabled) {
      return Array.from(legacyJoinRoles, ([id, label]) => ({
        id,
        label: t(label, { ns: 'workspace' }),
        role: id,
      }))
    }

    return (roles.data ?? []).flatMap(({ id, name, isBuiltin, roleKey, roleTag }) => {
      if (!id || roleTag === OWNER_ROLE_TAG)
        return []

      return [{
        id,
        label: isBuiltin === true && roleKey
          ? t(`presetRoles.${roleKey}.name`, {
            ns: 'rbac',
            defaultValue: name ?? id,
          })
          : (name ?? id),
        role: isBuiltin === true && roleTag && legacyJoinRoles.has(roleTag) ? roleTag : undefined,
        rbacRole: id,
      }]
    })
  }, [rbacDisabled, roles.data, t])

  const isRoleAvailable = (id: string) => roleOptions.some(role => role.id === id)

  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues: {
      email: '',
      workspaceName: workspace?.name,
      workspaceId: workspace?.id,
      role: roleOptions[0]?.id ?? '',
    },
    onSubmit: async ({ value }) => {
      const selectedRole = roleOptions.find(role => role.id === value.role)
      if (!selectedRole)
        return

      await joinWorkspace({
        email: value.email,
        id: value.workspaceId,
        role: selectedRole.role,
        rbacRole: selectedRole.rbacRole,
      })
      toast.success(t('join.successTip', { ns: 'workspace' }))
      Form.reset()
    },
  })

  useEffect(() => {
    if (!Form.state.values.role && roleOptions[0]?.id)
      Form.setFieldValue('role', roleOptions[0].id)
  }, [Form, roleOptions])

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          if (!isOpen)
            Form.reset()

          setOpen(isOpen)
        }}
      >
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t('join.title', { ns: 'workspace' })}</DialogTitle>
            <DialogDescription />
          </DialogHeader>
          <form onSubmit={(e) => {
            e.preventDefault()
            Form.handleSubmit()
          }} className="space-y-8">
            <FieldGroup>
              <Form.Field
                name="workspaceName"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('add.name', { ns: 'workspace' })}</FieldLabel>
                      <Input disabled
                        placeholder={t('add.namePlaceholder', { ns: 'workspace' })}
                        value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                      />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="workspaceId"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field hidden data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('join.id', { ns: 'workspace' })}</FieldLabel>
                      <Input
                        placeholder={t('join.idPlaceholder', { ns: 'workspace' }) as string}
                        value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                      />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <Form.Field
                name="role"
                children={(field) => {
                  const roleUnavailable = !!field.state.value && !isRoleAvailable(field.state.value)
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={roleUnavailable || isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('join.role', { ns: 'workspace' })}</FieldLabel>
                      <Select
                        onValueChange={v => field.handleChange(v)}
                        value={field.state.value}
                      >
                        <SelectTrigger className='w-full' aria-invalid={roleUnavailable || isInvalid}>
                          <SelectValue placeholder={t('join.rolePlaceholder', { ns: 'workspace' })} />
                        </SelectTrigger>
                        <SelectContent>
                          {roleOptions.map(role => (
                            <SelectItem key={role.id} value={role.id}>
                              {role.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </FieldContent>
                    {roleUnavailable
                      ? <FieldError>{t('join.roleUnavailable', { ns: 'workspace' })}</FieldError>
                      : isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />

              <Form.Field
                name="email"
                children={(field) => {
                  const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                  return <Field data-invalid={isInvalid}>
                    <FieldContent>
                      <FieldLabel>{t('join.email', { ns: 'workspace' })}</FieldLabel>
                      <Input
                        placeholder={t('join.emailPlaceholder', { ns: 'workspace' }) as string}
                        value={field.state.value}
                        onChange={e => field.handleChange(e.target.value)}
                      />
                    </FieldContent>
                    {isInvalid && <FieldError errors={field.state.meta.errors} />}
                  </Field>
                }}
              />
              <DialogFooter>
                <DialogClose asChild>
                  <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
                </DialogClose>
                <Form.Subscribe
                  selector={s => [s.canSubmit, s.isSubmitting, s.values.role] as const}
                  children={([canSubmit, isSubmitting, role]) => {
                    return <Button disabled={!canSubmit || isSubmitting || !isRoleAvailable(role)} loading={isSubmitting} type="submit">
                      {t('save', { ns: 'common' })}
                    </Button>
                  }} />
              </DialogFooter>
            </FieldGroup>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}

export default React.memo(JoinMemberDialog)
