'use client'
import Loading from '../loading'
import { useTranslation } from 'react-i18next'
import { Progress } from '../ui/progress'
import { cn } from '@/lib/utils'
import type { PasswordStrengthLevel } from '@/server/api/enterprise'

type CheckPasswordStrengthProps = {
  isPending: boolean
  level: PasswordStrengthLevel | undefined
}

const CheckPasswordStrength = ({ isPending, level }: CheckPasswordStrengthProps) => {
  const { t } = useTranslation()
  const initValueMap: Record<PasswordStrengthLevel, number> = {
    PASSWORD_STRENGTH_LEVEL_UNSPECIFIED: 0,
    PASSWORD_STRENGTH_LEVEL_WEAK: 20,
    PASSWORD_STRENGTH_LEVEL_MEDIUM: 75,
    PASSWORD_STRENGTH_LEVEL_STRONG: 100,
  }
  const levelLabelMap: Record<PasswordStrengthLevel, string> = {
    PASSWORD_STRENGTH_LEVEL_UNSPECIFIED: t('resetPasswordForm.unspecified', { ns: 'login' }),
    PASSWORD_STRENGTH_LEVEL_WEAK: t('resetPasswordForm.weak', { ns: 'login' }),
    PASSWORD_STRENGTH_LEVEL_MEDIUM: t('resetPasswordForm.medium', { ns: 'login' }),
    PASSWORD_STRENGTH_LEVEL_STRONG: t('resetPasswordForm.strong', { ns: 'login' }),
  }
  const score = level ? initValueMap[level] : 0

  return <div className="flex h-5 items-center gap-2">
    <Progress value={score} max={100} className='h-1 w-32'
      indicatorClassName={cn('bg-transparent',
        level === 'PASSWORD_STRENGTH_LEVEL_UNSPECIFIED' && 'bg-transparent',
        level === 'PASSWORD_STRENGTH_LEVEL_WEAK' && 'bg-red-400',
        level === 'PASSWORD_STRENGTH_LEVEL_MEDIUM' && 'bg-yellow-400',
        level === 'PASSWORD_STRENGTH_LEVEL_STRONG' && 'bg-green-400')}
    />
    {
      isPending ? <div className='h-4 w-4'><Loading /></div>
        : <span className="text-xs text-muted-foreground capitalize">{
          levelLabelMap[level ?? 'PASSWORD_STRENGTH_LEVEL_UNSPECIFIED']
        }</span>
    }
  </div>
}
export default CheckPasswordStrength
