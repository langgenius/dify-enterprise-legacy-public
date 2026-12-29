'use client'

import type { TFunction } from 'i18next'
import type { ColumnDef } from '@tanstack/react-table'
import { Dot } from 'lucide-react'
import ChannelIcon from '@/components/contacts/channel-icon'
import { toUiProvider } from '@/components/im-platform/im-api-adapter'
import CellAction from './cell/cell-action'
import WorkspaceHoverCard from './workspace-hover-card'
import { MemberTime } from './member-time'
import MemberNameCell from './member-name-cell'
import type { AccountDetail, AccountDetail_Group, MemberIMContact } from '@/server/api/enterprise'
import { Badge } from '@/components/ui/badge'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Button } from '@/components/ui/button'
import { useTranslation } from 'react-i18next'
import { ScrollArea } from '@/components/ui/scroll-area'
import { type PropsWithChildren, useCallback, useRef } from 'react'
import { Label } from '@/components/ui/label'
import { useMemberStore } from './store'
import { useGlobalStore } from '@/context/global-context'
import { useHoverPopover } from './use-hover-popover'

type MemberContactActions = {
  contacts?: Record<string, MemberIMContact>
  disabled: boolean
  openContact: (contactId: string) => Promise<void>
  registerTrigger: (contactId: string, button: HTMLButtonElement | null) => void
}

export const getColumns = (t: TFunction, im?: MemberContactActions) => {
  function getContactSummary(member: AccountDetail) {
    const accountId = member.account?.id
    return accountId ? im?.contacts?.[accountId] : undefined
  }

  const columns: ColumnDef<AccountDetail>[] = [
    {
      accessorKey: 'account',
      header: t('table.Name', { ns: 'member' }),
      size: 240,
      cell: ({ row }) => <MemberNameCell account={row.original.account} />,
    },
    {
      accessorKey: 'groups',
      header: t('table.Groups', { ns: 'member' }),
      minSize: 128,
      cell: ({ row }) => {
        const groups = row.getValue<AccountDetail_Group[]>('groups') ?? []
        return renderGroups({
          groups,
          account: row.original,
        })
      },
    },
    {
      accessorKey: 'workspaces',
      header: t('table.Workspace - Role', { ns: 'member' }),
      size: 296,
      cell: ({ row }) => {
        const workspaces = row.original.workspaces
        return workspaces?.length
          ? <WorkspaceHoverCard key={row.original.account?.id} accountId={row.original.account?.id} workspaces={workspaces} />
          : null
      },
    },
    {
      accessorKey: 'status',
      header: t('table.Status', { ns: 'member' }),
      size: 104,
      cell: ({ row }) => {
        const status = row.getValue('status') as string
        return (
          <div className="flex items-center">
            <span>{status}</span>
            <Dot color={status === 'active' ? 'green' : 'red'} />
          </div>
        )
      },
    },
    {
      accessorKey: 'createdAt',
      header: t('table.Created At', { ns: 'member' }),
      size: 112,
      cell: ({ row }) => <MemberTime timestamp={row.original.createdAt} />,
    },
    {
      accessorKey: 'lastActiveAt',
      header: t('table.Last Active', { ns: 'member' }),
      size: 148,
      cell: ({ row }) => <MemberTime timestamp={row.original.lastActiveAt} relative />,
    },
  ]
  if (im) {
    columns.push({
      id: 'channels',
      header: t('column.channels', { ns: 'contacts' }),
      size: 180,
      cell: ({ row }) => (
        <div className="flex items-center gap-2">
          <ChannelIcon channel="email" />
          {getContactSummary(row.original)?.imBindings?.map((binding) => {
            const provider = binding.provider && toUiProvider(binding.provider)
            return provider ? <ChannelIcon key={provider} channel={provider} /> : null
          })}
        </div>
      ),
    })
  }

  columns.push({
    id: 'actions',
    size: 48,
    cell: ({ row }) => {
      const contactId = getContactSummary(row.original)?.contactId
      return <CellAction
        data={row.original}
        contactAction={im && contactId ? {
          disabled: im.disabled,
          onSelect: () => void im.openContact(contactId),
          triggerRef: button => im.registerTrigger(contactId, button),
        } : undefined}
      />
    },
  })
  return columns
}

function renderGroups({ groups = [], account }: {
  groups?: AccountDetail_Group[],
  account: AccountDetail
}) {
  return (
    <GroupHoverCard groups={groups} account={account}>
      <button
        type="button"
        className="flex max-w-full items-center gap-x-1 rounded-sm text-left focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary/60"
      >
        {groups.length > 0 ? groups.slice(0, 2).map(group => (
          <Badge key={group.id} variant="secondary" className="min-w-0 shrink">
            <span className="truncate">{group.name}</span>
          </Badge>
        )) : <span>-</span>}
        {groups.length > 2 && <Badge variant="secondary" className="text-muted-foreground">+{groups.length - 2}</Badge>}
      </button>
    </GroupHoverCard>
  )
}

function GroupHoverCard({ children, groups, account }: PropsWithChildren<{
  account: AccountDetail;
  groups: AccountDetail_Group[]
}>) {
  const { t } = useTranslation()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const updateMember = useMemberStore(s => s.updateMember)
  const setShowEditMemberGroupDialog = useMemberStore(s => s.setShowEditMemberGroupDialog)
  const editButton = useRef<HTMLButtonElement>(null)
  const { open, onOpenChange, triggerProps, contentProps } = useHoverPopover(editButton)
  const handleEdit = useCallback(() => {
    onOpenChange(false)
    updateMember(account)
    setShowEditMemberGroupDialog(true)
  }, [account, onOpenChange, updateMember, setShowEditMemberGroupDialog])
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild {...triggerProps}>
        {children}
      </PopoverTrigger>
      <PopoverContent
        aria-label={t('table.joinedGroup', { ns: 'member' })}
        align="start"
        collisionPadding={8}
        className="w-48"
        {...contentProps}
      >
        <div className='flex items-center justify-between'>
          <Label className='font-semibold'>{t('table.joinedGroup', { ns: 'member' })}</Label>
          <Button ref={editButton} disabled={scimSettings.enabled} variant='link' className='text-primary' size='sm' onClick={handleEdit}>{t('edit', { ns: 'common' })}</Button>
        </div>
        <ScrollArea className='max-h-[300px] overflow-y-auto'>
          <div className='flex flex-col gap-y-2 text-muted-foreground'>
            {
              groups.length > 0 ? groups.map(group => (<p key={group.id} className="wrap-anywhere">{group.name}</p>)) : <p className='pt-4 text-center text-xs text-muted-foreground'>{t('table.noGroupFound', { ns: 'member' })}</p>
            }
          </div>
        </ScrollArea>
      </PopoverContent>
    </Popover>
  )
}
