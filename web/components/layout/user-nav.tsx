'use client'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { languages } from '@/i18n/languages'
import I18n from '@/context/i18n'

import type { Locale } from '@/i18n'
import useLoginStore, { LoginFormType } from '@/context/login-store'
import { useGlobalStore } from '@/context/global-context'
import { useInvalidLoginStatus, useLogout } from '@/services/auth'
import { useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { useContext } from 'use-context-selector'

export function UserNav() {
  const setFormType = useLoginStore(s => s.setFormType)
  const userInfo = useGlobalStore(s => s.userInfo)
  const { setLocaleOnClient } = useContext(I18n)
  const { t } = useTranslation()
  const { mutateAsync: logout } = useLogout()

  const router = useRouter()
  const invalidateLoginStatus = useInvalidLoginStatus()

  const signOut = async () => {
    await logout()
    setFormType(LoginFormType.SIGNIN)
    invalidateLoginStatus()
    router.push('/')
  }

  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger>
          <Avatar className="h-8 w-8">
            <AvatarFallback className='bg-primary text-white'>
              {userInfo?.name?.[0]?.toUpperCase() ?? '-'}
            </AvatarFallback>
          </Avatar>
        </DropdownMenuTrigger>
        <DropdownMenuPortal>
          <DropdownMenuContent className="w-56" align="end" forceMount>
            <DropdownMenuLabel className="font-normal">
              <div className="flex flex-col space-y-1">
                <p className="system-sm leading-none font-medium">
                  {userInfo?.name}
                </p>
                <p className="text-xs leading-none text-muted-foreground">
                  {userInfo?.email}
                </p>
              </div>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <span>{t('language', { ns: 'common' })}</span>
              </DropdownMenuSubTrigger>
              <DropdownMenuPortal>
                <DropdownMenuSubContent>
                  {languages
                    .filter(item => item.supported)
                    .map(item => (
                      <DropdownMenuItem
                        key={item.value}
                        onSelect={() => {
                          setLocaleOnClient(item.value as Locale)
                        }}
                      >
                        {item.name}
                      </DropdownMenuItem>
                    ))}
                </DropdownMenuSubContent>
              </DropdownMenuPortal>
            </DropdownMenuSub>
            <DropdownMenuItem onClick={() => signOut()}>
              {t('logout', { ns: 'login' })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenuPortal>
      </DropdownMenu>
    </>
  )
}
