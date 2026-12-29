import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useGetLanguage } from '@/context/i18n'
import { FormFieldType } from '../../credential-types'
import type { FC } from 'react'
import { memo } from 'react'

type FormFieldItemProps = {
  name: string
  value?: string | number
  onValueChange?: (value: string | number) => void
  type: FormFieldType
  placeholder?: { [key: string]: string }
  options?: {
    value: string;
    label: { [key: string]: string }
  }[]
}

const FormFieldItem: FC<FormFieldItemProps> = (props) => {
  const { name, value, type, placeholder, options, onValueChange } = props
  const language = useGetLanguage()

  if (type === FormFieldType.SELECT) {
    return <Select name={name} value={typeof value === 'string' ? value : undefined} onValueChange={onValueChange}>
      <SelectTrigger>
        <SelectValue placeholder={placeholder?.[language] || placeholder?.en_US} />
      </SelectTrigger>
      <SelectContent>
        {options?.map(option => (
          <SelectItem key={option.value} value={option.value}>{option.label[language] || option.label.en_US}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  }
  if (type === FormFieldType.RADIO) {
    return <RadioGroup className='flex items-center gap-x-2' id={name} value={typeof value === 'string' ? value : undefined} onValueChange={onValueChange}>
      {options?.map(option => (
        <div key={option.value} className='flex items-center gap-x-1'>
          <RadioGroupItem value={option.value} id={`${name}-${option.value}`} />
          <Label htmlFor={`${name}-${option.value}`}>{option.label[language] || option.label.en_US}</Label>
        </div>
      ))}
    </RadioGroup>
  }

  if (type === FormFieldType.INPUT || type === FormFieldType.TEXT_INPUT) {
    return <Input autoComplete='off' id={name} placeholder={placeholder?.[language] || placeholder?.en_US}
      type='text'
      value={value ?? ''}
      onChange={e => onValueChange?.(e.target.value)}
      className='rounded border border-gray-300 px-2 py-1' />
  }

  if (type === FormFieldType.SECRET_INPUT) {
    return <Input autoComplete='off' id={name} placeholder={placeholder?.[language] || placeholder?.en_US}
      type='password'
      value={value ?? ''}
      onChange={e => onValueChange?.(e.target.value)}
      className='rounded border border-gray-300 px-2 py-1' />
  }

  if (type === FormFieldType.NUMBER_INPUT) {
    return <Input autoComplete='off' id={name} placeholder={placeholder?.[language] || placeholder?.en_US}
      type='number'
      value={value ?? ''}
      onChange={(e) => {
        const numberValue = e.target.value === '' ? '' : Number(e.target.value)
        if (numberValue === '' || !Number.isNaN(numberValue))
          onValueChange?.(numberValue)
      }}
      className='rounded border border-gray-300 px-2 py-1' />
  }
  if (type === FormFieldType.BOOLEAN) {
    return <RadioGroup className='flex items-center gap-x-2' id={name} value={value === 'true' ? 'true' : 'false'} onValueChange={val => onValueChange?.(val)}>
      <div className='flex items-center gap-x-1'>
        <RadioGroupItem value='true' id={`${name}-true`} />
        <Label htmlFor={`${name}-true`}>True</Label>
      </div>
      <div className='flex items-center gap-x-1'>
        <RadioGroupItem value='false' id={`${name}-false`} />
        <Label htmlFor={`${name}-false`}>False</Label>
      </div>
    </RadioGroup>
  }
}
export default memo(FormFieldItem)
