import Loading from '@/components/loading'
import { Button } from '@/components/ui/button'
import { Field, FieldError } from '@/components/ui/field'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'
import type { Env, EnvItem } from '@/server/api/plugin_manager'
import type { UseMutationResult, UseQueryResult } from '@tanstack/react-query'
import { Trash } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import Input from '../base/input'

export type EnvListProps = {
  useFetch: () => UseQueryResult<Env, Error>
  useSave: () => UseMutationResult<any, Error, EnvItem, unknown>
  useDelete: () => UseMutationResult<any, Error, string, unknown>
}

const COMMON_CLASS_NAME = cn('mb-4 grid grid-cols-[5fr_5fr_1fr] items-center gap-4')
const MAX_NAME_LENGTH = 255
const MAX_VALUE_LENGTH = 65535
const NAME_REGEX = /^[A-Za-z_][A-Za-z0-9_]*$/

export const EnvList = ({ useFetch, useSave, useDelete }: EnvListProps) => {
  const { data: env, isLoading } = useFetch()
  const { t } = useTranslation()
  const nameInputRef = useRef<HTMLInputElement>(null)
  const [newName, setNewName] = useState('')
  const [newValue, setNewValue] = useState('')
  const [deletingName, setDeletingName] = useState('')
  const [valid, setValid] = useState(false)
  const [validationMessages, setValidationMessages] = useState<string[]>([])
  const [isEditing, setIsEditing] = useState(false)

  const { mutateAsync: createOrUpdateGlobalEnv } = useSave()
  const { mutateAsync: deleteGlobalEnv, isPending: isDeletePending } = useDelete()

  const valueInputRef = useRef<HTMLInputElement>(null)
  const onKeyDown = useCallback((e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter')
      valueInputRef.current?.focus()
  }, [])

  if (isLoading) return <Loading />

  const validate = (name: string, value: string) => {
    const lengthValid = name.length > 0 && name.length <= MAX_NAME_LENGTH && value.length <= MAX_VALUE_LENGTH
    const uniqueValid = !env?.items?.some(item => item.name === name)
    const messages = []
    let valid = true
    if (!lengthValid) {
      messages.push(t('env.name.error.length', {
        ns: 'pluginManage',
        length: MAX_NAME_LENGTH,
      }))
      valid = false
    }
    if (!uniqueValid) {
      messages.push(t('env.name.error.unique', { ns: 'pluginManage' }))
      valid = false
    }
    if (value.length > MAX_VALUE_LENGTH) {
      messages.push(t('env.value.error.length', {
        ns: 'pluginManage',
        length: MAX_VALUE_LENGTH,
      }))
      valid = false
    }
    if (name) {
      if (!NAME_REGEX.test(name)) {
        messages.push(t('env.name.error.pattern', {
          ns: 'pluginManage',
          pattern: NAME_REGEX.source,
        }))
        valid = false
      }
    }

    setValid(valid)
    setValidationMessages(messages)
  }

  const handleNameChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    validate(e.target.value, newValue)
    setNewName(e.target.value)
  }
  const handleValueChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    validate(newName, e.target.value)
    setNewValue(e.target.value)
  }

  const handleSave = async () => {
    await createOrUpdateGlobalEnv({
      name: newName,
      value: newValue,
    })
    setNewName('')
    setNewValue('')
    nameInputRef.current?.focus()
  }

  const handleDelete = async (name: string) => {
    setDeletingName(name)
    try {
      await deleteGlobalEnv(name)
    }
    finally {
      setDeletingName('')
    }
  }
  const renderDeleteIcon = (name: string) => {
    const isDeleting = isDeletePending && deletingName === name
    return <Button loading={isDeleting} variant='ghost' size='icon' onClick={() => handleDelete(name)}>
      {isDeleting ? <div /> : <Trash size={16} className='stroke-gray-500' />}
    </Button>
  }
  const onFocus = () => {
    setIsEditing(true)
  }
  const onBlur = () => {
    setIsEditing(false)
    validate(newName, newValue)
    if (newName && newValue && valid)
      handleSave()
  }

  return (
    <div>
      <div className={COMMON_CLASS_NAME}>
        <Label className='text-muted-foreground'>{t('env.name.label', { ns: 'pluginManage' })}</Label>
        <Label className='text-muted-foreground'>{t('env.value.label', { ns: 'pluginManage' })}</Label>
        <div></div>
      </div>
      <div>
        {env?.items?.map((item) => {
          return (
            <div key={item.name} className={COMMON_CLASS_NAME}>
              <Input
                disabled
                value={item.name}
                placeholder=''
                className='disabled:bg-gray-100'
              />
              <Input
                disabled
                value={item.value}
                placeholder=''
                className='disabled:bg-gray-100'
              />
              {renderDeleteIcon(item.name || '')}
            </div>
          )
        })}
      </div>
      <div className={COMMON_CLASS_NAME}>
        <Field>
          <Input
            ref={nameInputRef}
            value={newName}
            placeholder=''
            onChange={handleNameChange}
            onFocus={onFocus}
            onBlur={onBlur}
            onKeyDown={onKeyDown}
            showClearIcon
          />
        </Field>
        <Field>
          <Input
            ref={valueInputRef}
            value={newValue}
            placeholder=''
            onChange={handleValueChange}
            onFocus={onFocus}
            onBlur={onBlur}
            onKeyDown={(e) => {
              if (e.key === 'Enter')
                handleSave()
            }}
            showClearIcon
          />
        </Field>
      </div>
      {isEditing && validationMessages.length > 0 && (
        <div className="mt-2">
          <FieldError className="inline overflow-visible" errors={validationMessages.map(message => ({ message }))} />
        </div>
      )}
    </div>
  )
}
