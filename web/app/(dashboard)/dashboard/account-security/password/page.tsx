'use client'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useLogout, useResetPassword } from '@/services/auth'
import { useRouter } from 'next/navigation'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import React, { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { useCheckPasswordStrength, useGetPasswordPolicy } from '@/services/password-policy'
import { useForm } from '@tanstack/react-form'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import Input from '@/components/base/form/components/input'
import { useGlobalStore } from '@/context/global-context'
import CheckPasswordStrength from '@/components/password/check-password-strength'
import { useDebounceFn } from 'ahooks'

const hasSequentialRun = (value: string) => {
  for (let i = 0; i <= value.length - 3; i++) {
    const segment = value.slice(i, i + 3)
    const isAlphabetic = /^[a-zA-Z]+$/.test(segment)
    const isNumeric = /^\d+$/.test(segment)

    if (!isAlphabetic && !isNumeric)
      continue

    const [first, second, third] = segment.split('').map(char => char.charCodeAt(0))
    if (second === first + 1 && third === second + 1)
      return true
  }

  return false
}

const ProfileDialog = () => {
  const { t } = useTranslation()
  const passwordStatus = useGlobalStore(s => s.passwordStatus)
  const setFormType = useLoginStore(s => s.setFormType)
  const router = useRouter()
  const [open, setOpen] = React.useState(true)
  const { mutateAsync: resetPassword } = useResetPassword()
  const { mutateAsync: logout } = useLogout()
  const { data: passwordPolicy } = useGetPasswordPolicy()
  const { isPending: isCheckingPasswordStrength, data: level, mutateAsync: calcScore } = useCheckPasswordStrength()
  const { run: debouncedCalcScore } = useDebounceFn(calcScore, { wait: 500 })

  const resolvedPolicy = React.useMemo(() => ({
    minLength: passwordPolicy?.minLength ?? 8,
    requireDigit: passwordPolicy?.requireDigit ?? true,
    requireLowercase: passwordPolicy?.requireLowercase ?? true,
    requireUppercase: passwordPolicy?.requireUppercase ?? true,
    requireSpecial: passwordPolicy?.requireSpecial ?? false,
    forbidRepeated: passwordPolicy?.forbidRepeated ?? false,
    forbidSequential: passwordPolicy?.forbidSequential ?? false,
  }), [passwordPolicy])

  const passwordSchemaFactory = React.useCallback(() => {
    const requiredMessage = t('resetPasswordForm.passwordRequired', { ns: 'login' })
    const lengthMessage = t('resetPasswordForm.passwordLength', {
      ns: 'login',
      count: resolvedPolicy.minLength,
    })
    const formatMessage = t('resetPasswordForm.passwordFormatError', { ns: 'login' })
    const uppercaseMessage = t('resetPasswordForm.uppercaseRequired', { ns: 'login' })
    const lowercaseMessage = t('resetPasswordForm.lowercaseRequired', { ns: 'login' })
    const digitMessage = t('resetPasswordForm.digitRequired', { ns: 'login' })
    const specialCharMessage = t('resetPasswordForm.specialCharRequired', { ns: 'login' })
    const repeatedMessage = t('resetPasswordForm.repeatedCharForbidden', { ns: 'login' })
    const sequentialMessage = t('resetPasswordForm.sequentialCharForbidden', { ns: 'login' })

    const minLength = resolvedPolicy.minLength > 0 ? resolvedPolicy.minLength : 8

    return z
      .string({ error: requiredMessage })
      .min(minLength, { message: lengthMessage })
      .superRefine((value, ctx) => {
        let invalid = false
        let message = formatMessage
        if (!invalid && resolvedPolicy.requireUppercase && !/[A-Z]/.test(value)) {
          invalid = true
          message = uppercaseMessage
        }
        if (!invalid && resolvedPolicy.requireLowercase && !/[a-z]/.test(value)) {
          invalid = true
          message = lowercaseMessage
        }
        if (!invalid && resolvedPolicy.requireDigit && !/\d/.test(value)) {
          invalid = true
          message = digitMessage
        }
        if (!invalid && resolvedPolicy.requireSpecial && !/[!@#$%^&*()\-_+=\[\]{}|;:,.?\/]/.test(value)) {
          invalid = true
          message = specialCharMessage
        }

        if (!invalid && resolvedPolicy.forbidRepeated && /(.)\1{2,}/.test(value)) {
          invalid = true
          message = repeatedMessage
        }

        if (!invalid && resolvedPolicy.forbidSequential && hasSequentialRun(value)) {
          invalid = true
          message = sequentialMessage
        }

        if (invalid) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            message,
          })
        }
      })
  }, [resolvedPolicy, t])

  const formSchema = React.useMemo(() => {
    const currentPasswordSchemaBase = z.string({ error: t('resetPasswordForm.passwordRequired', { ns: 'login' }) }).min(8, t('minLengthTip', { ns: 'passwordPolicy' })).max(64, t('maxLengthTip', { ns: 'passwordPolicy' }))
    const currentPasswordSchema = passwordStatus?.changeReason === 'PASSWORD_CHANGE_REASON_TEMP'
      ? z.string().optional()
      : currentPasswordSchemaBase

    return z.object({
      current_password: currentPasswordSchema,
      new_password: passwordSchemaFactory(),
      confirm_password: passwordSchemaFactory(),
    })
  }, [passwordSchemaFactory, passwordStatus, t])
  const defaultValues: z.infer<typeof formSchema> = {
    current_password: '',
    new_password: '',
    confirm_password: '',
  }
  const Form = useForm({
    validators: {
      onChange: formSchema,
    },
    defaultValues,
    onSubmit: async ({ value }) => {
      if (value.new_password !== value.confirm_password) {
        toast.error(t('resetPasswordForm.password.notMatch', { ns: 'login' }))
        return
      }
      if (level === 'PASSWORD_STRENGTH_LEVEL_WEAK') {
        toast.error(t('resetPasswordForm.passwordTooWeak', { ns: 'login' }))
        return
      }

      await resetPassword(
        {
          currentPassword: value.current_password,
          newPassword: value.new_password,
          confirmPassword: value.confirm_password,
        },
      )
      await logout()
      toast.success(t('resetPasswordForm.success', { ns: 'login' }))
      Form.reset()
      setOpen(false)
      setFormType(LoginFormType.SIGNIN)
    },
  })

  const handleDialogOpenChange = useCallback((open: boolean) => {
    if (open)
      setOpen(true)

    if (passwordStatus?.requirePasswordChange === false && !open) {
      Form.reset()
      router.back()
      setOpen(false)
    }
  }, [Form, passwordStatus, router])

  return (
    <Dialog
      open={open}
      onOpenChange={handleDialogOpenChange}
    >
      <DialogContent showCloseButton={!passwordStatus?.requirePasswordChange} className="sm:max-w-[480px]" onEscapeKeyDown={(e) => {
        e.preventDefault()
      }} onPointerDownOutside={(e) => {
        e.preventDefault()
      }}>
        <DialogHeader>
          <DialogTitle>{t('resetPasswordForm.title', { ns: 'login' })}</DialogTitle>
          <DialogDescription></DialogDescription>
        </DialogHeader>

        <form onSubmit={(e) => {
          e.preventDefault()
          Form.handleSubmit()
        }} className="space-y-8">
          {passwordStatus && passwordStatus.changeReason !== 'PASSWORD_CHANGE_REASON_TEMP'
            && <Form.Field
              name="current_password"
              children={(field) => {
                const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
                return <Field data-invalid={isInvalid}>
                  <FieldLabel className='text-zinc-950'>
                    {t('resetPasswordForm.current', { ns: 'login' })}
                  </FieldLabel>
                  <Input
                    type="password"
                    placeholder={
                      t('resetPasswordForm.currentPlaceholder', { ns: 'login' },
                      ) as string
                    }
                    value={field.state.value}
                    onChange={e => field.handleChange(e.target.value)}
                  />
                  {isInvalid && <FieldError errors={field.state.meta.errors} />}
                </Field>
              }
              }
            />}
          <Form.Field
            name="new_password"
            children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              const isTouched = field.state.meta.isTouched
              const errors = field.state.meta.errors
              return <Field data-invalid={isInvalid}>
                <FieldLabel className='text-zinc-950'>{t('resetPasswordForm.new', { ns: 'login' })}</FieldLabel>
                <Input
                  type="password"
                  placeholder={
                    t('resetPasswordForm.newPlaceholder', { ns: 'login' }) as string
                  }
                  value={field.state.value}
                  onChange={(e) => {
                    field.handleChange(e.target.value)
                    isTouched && field.state.meta.isValid && debouncedCalcScore(e.target.value)
                  }}
                />
                {isInvalid && <FieldError errors={errors} />}
                {isTouched && errors.length <= 0 && <CheckPasswordStrength isPending={isCheckingPasswordStrength} level={level} />}
              </Field>
            }
            }
          />
          <Form.Field
            name="confirm_password"
            validators={{
              onChangeListenTo: ['new_password'],
              onChange({ value, fieldApi }) {
                if (value !== fieldApi.form.getFieldValue('new_password'))
                  return { message: t('resetPasswordForm.password.notMatch', { ns: 'login' }) as string }
                return undefined
              },
            }}
            children={(field) => {
              const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid
              return <Field data-invalid={isInvalid}>
                <FieldLabel className='text-zinc-950'>
                  {t('resetPasswordForm.confirm', { ns: 'login' })}
                </FieldLabel>
                <Input
                  type="password"
                  placeholder={
                    t('resetPasswordForm.confirmPlaceholder', { ns: 'login' },
                    ) as string
                  }
                  value={field.state.value}
                  onChange={e => field.handleChange(e.target.value)}
                />
                {isInvalid && <FieldError errors={field.state.meta.errors} />}
              </Field>
            }}
          />
          <DialogFooter>
            {!passwordStatus?.requirePasswordChange && <DialogClose asChild>
              <Button className='mr-2' variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
            </DialogClose>}
            <Form.Subscribe selector={s => s.isSubmitting} children={isSubmitting => (
              <Button disabled={isSubmitting || isCheckingPasswordStrength} loading={isSubmitting || isCheckingPasswordStrength} type="submit">
                {t('save', { ns: 'common' })}
              </Button>
            )}>
            </Form.Subscribe>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog >
  )
}

export default ProfileDialog
