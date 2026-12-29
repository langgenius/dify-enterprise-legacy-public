import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { cn } from '@/lib/utils'

type MemberIdentityProps = {
  name?: string
  email?: string
  className?: string
}

/** Avatar plus the member's display name over their email. */
export default function MemberIdentity({ name, email, className }: MemberIdentityProps) {
  const displayName = name || email || ''
  return (
    <div className={cn('flex min-w-0 items-center gap-x-2', className)}>
      <Avatar className='h-8 w-8 shrink-0'>
        <AvatarFallback className='bg-primary text-white'>{displayName[0]?.toUpperCase() ?? ''}</AvatarFallback>
      </Avatar>
      <div className='flex min-w-0 flex-col'>
        <span className='truncate'>{displayName}</span>
        {!!email && <span className='truncate text-sm text-gray-500'>{email}</span>}
      </div>
    </div>
  )
}
