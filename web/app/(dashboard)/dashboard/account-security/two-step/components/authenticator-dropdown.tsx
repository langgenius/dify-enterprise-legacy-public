'use client'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useGlobalStore } from '@/context/global-context'
import { MoreHorizontalIcon } from 'lucide-react'
import { useRouter } from 'next/navigation'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import DeleteUserMFADialog from './delete-dialog'

export default function AuthenticatorDropDown() {
  const router = useRouter()
  const { t } = useTranslation()
  const mfaInfo = useGlobalStore(s => s.mfa)

  const handleModify = useCallback(() => {
    router.push('./two-step/config')
  }, [router])

  const [open, setOpen] = useState(false)

  return <>
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant='ghost' size='sm'>
          <MoreHorizontalIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-56">
        <DropdownMenuItem className="cursor-pointer" onClick={handleModify}>
          {t('edit', { ns: 'common' })}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={mfaInfo.globalEnabled} className="cursor-pointer text-destructive" onClick={() => {
          setOpen(true)
        }}>
          {t('delete', { ns: 'common' })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
    <DeleteUserMFADialog open={open} onOpenChange={setOpen} />
  </>
}
