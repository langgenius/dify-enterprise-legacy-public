'use client'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useSearchParams } from 'next/navigation'
import { EllipsisVertical, X } from 'lucide-react'
import { useDebounceFn } from 'ahooks'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import AddMemberDialog from '@/components/tables/member-tables/add-member-dialog'
import { getColumns } from '@/components/tables/member-tables/columns'
import { MemberTableClock } from '@/components/tables/member-tables/member-time'
import { Heading } from '@/components/ui/heading'
import { Separator } from '@/components/ui/separator'
import { useMembers } from '@/services/members'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import EditMemberGroupDialog from '@/components/tables/member-tables/cell/edit-member-groups'
import AddMemberGroupDialog from '@/components/tables/member-tables/add-member-group-dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import SCIMSyncDialog from '@/components/tables/member-tables/scim-sync-dialog'
import { useGlobalStore } from '@/context/global-context'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useDayjs } from '@/hooks/use-dayjs'
import { StandardTable } from '@/components/base/standard-table'
import ChangeIdentityDialog from '@/components/contacts/change-identity-dialog'
import type { Contact, ImBinding } from '@/components/contacts/types'
import { ImManagementProvider, useOptionalImManagement } from '@/components/im-platform/im-management'
import { useCurrentUser } from '@/services/auth'
import { useLicenseStatus } from '@/services/license'
import { LicenseStatusEnum } from '@/types/license'

export default function MemberPage() {
  const user = useCurrentUser()
  const { data: license } = useLicenseStatus()
  if (user.isError || !user.data?.id || !license?.status || license.status === LicenseStatusEnum.OVER_LIMIT)
    return <Members />

  return (
    <ImManagementProvider key={user.data.id} userId={user.data.id}>
      <Members />
    </ImManagementProvider>
  )
}

function Members() {
  const { t } = useTranslation()
  const searchParams = useSearchParams()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const dayjs = useDayjs()
  const [workspaceId, setWorkspaceId] = useState<string>(
    searchParams.get('workspaceId') || '',
  )
  const [email, setEmail] = useState<string>('')
  const [status, setStatus] = useState<string>('active')
  const [group, setGroup] = useState<string>('')

  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const [workspaceIdFilter, setWorkspaceIdFilter] = useState<string>('')
  const [emailFilter, setEmailFilter] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('active')
  const [groupFilter, setGroupFilter] = useState<string>('')

  const { data: members, isFetching } = useMembers({
    reverse: true,
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    email: emailFilter,
    status: statusFilter,
    workspaceId: workspaceIdFilter,
    groupName: groupFilter,
  })

  const { run: updateFilter } = useDebounceFn((value) => {
    const { email, status, workspaceId, group } = value
    setWorkspaceIdFilter(workspaceId)
    setEmailFilter(email)
    setStatusFilter(status)
    setGroupFilter(group)
  }, { wait: 500 })
  useEffect(() => {
    updateFilter({
      email,
      status,
      workspaceId,
      group,
    })
  }, [email, status, workspaceId, updateFilter, group])

  const reset = () => {
    setPagination({
      pageIndex: 0,
      pageSize: 10,
    })
    setGroup('')
    setWorkspaceId('')
    setEmail('')
    setStatus('active')
  }

  const breadcrumbItems = [{
    title: 'Members',
    link: '/dashboard/members',
  }]
  const im = useOptionalImManagement()
  const [activeContact, setActiveContact] = useState<Contact | null>(null)
  const [loadingContact, setLoadingContact] = useState(false)
  const [detailError, setDetailError] = useState(false)
  const actionButtons = useRef(new Map<string, HTMLButtonElement>())
  const activePlatform = im?.platforms.find(platform => platform.enabled)
  const getContact = im?.getContact

  const openContact = useCallback(async (contactId: string) => {
    if (!getContact)
      return
    setLoadingContact(true)
    setDetailError(false)
    try {
      setActiveContact(await getContact(contactId))
    }
    catch {
      setDetailError(true)
    }
    finally {
      setLoadingContact(false)
    }
  }, [getContact])

  const showChannels = Boolean(im)
  const imActionDisabled = loadingContact || Boolean(im?.channelsLoading || im?.channelsError)
  const { imContactsByAccountId } = members
  const columns = useMemo(() => getColumns(t, showChannels ? {
    contacts: imContactsByAccountId,
    disabled: imActionDisabled,
    openContact,
    registerTrigger: (contactId, button) => {
      if (button)
        actionButtons.current.set(contactId, button)
      else
        actionButtons.current.delete(contactId)
    },
  } : undefined), [t, showChannels, imContactsByAccountId, imActionDisabled, openContact])

  async function saveBinding(binding: ImBinding | null) {
    if (!im || !activeContact || !activePlatform)
      return false
    const saved = await im.setBinding(activeContact.id, activePlatform.provider, binding)
    if (saved)
      setActiveContact(null)
    return saved
  }

  const [openSCIMSyncDialog, setOpenSCIMSyncDialog] = useState(false)

  return (
    <>
      <div className="flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
        <BreadCrumb items={breadcrumbItems} />

        <div className="flex items-start justify-between">
          <Heading
            title={t('title', { ns: 'member' })}
            description={t('description', { ns: 'member' })}
          />
          <div className='flex items-center gap-x-4'>
            {scimSettings.enabled && <Tooltip>
              <TooltipTrigger asChild>
                <p className='text-muted-foreground'>{t('scim.enabledTip', { ns: 'authentication' })}</p>
              </TooltipTrigger>
              <TooltipContent>
                <p className='text-muted-foreground'>{t('scim.info.lastSyncTime', { ns: 'authentication' })}{scimSettings.lastSyncTime ? dayjs(scimSettings.lastSyncTime).format('YYYY-MM-DD HH:mm') : '-'}</p>
              </TooltipContent>
            </Tooltip>}
            {!scimSettings.enabled && <AddMemberDialog />}
            <AddMemberGroupDialog />
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size='icon' variant='secondary'><EllipsisVertical /></Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem onClick={() => setOpenSCIMSyncDialog(true)}>{t('scim.button', { ns: 'authentication' })}</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
        <Separator />

        <>
          <div className="flex justify-start gap-4">
            <Input placeholder={t('search.group', { ns: 'member' })} value={group} onChange={e => setGroup(e.target.value)} className='w-[200px]' />
            <Input
              placeholder={t('search.id', { ns: 'member' }) as string}
              value={workspaceId}
              onChange={event => setWorkspaceId(event.target.value)}
              className="w-[200px]"
            />
            <Input
              placeholder={t('search.email', { ns: 'member' }) as string}
              value={email}
              onChange={event => setEmail(event.target.value)}
              className="w-[200px]"
            />
            <Select onValueChange={setStatus} value={status}>
              <SelectTrigger className="w-[120px]">
                <SelectValue placeholder="Status" />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="all">
                    {t('search.status.all', { ns: 'member' })}
                  </SelectItem>
                  <SelectItem value="pending">
                    {t('search.status.pending', { ns: 'member' })}
                  </SelectItem>
                  <SelectItem value="active">
                    {t('search.status.active', { ns: 'member' })}
                  </SelectItem>
                  <SelectItem value="banned">
                    {t('search.status.banned', { ns: 'member' })}
                  </SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={reset}>
              {t('reset', { ns: 'common' })}
              <X className="ml-2 h-4 w-4" color="red" />
            </Button>
          </div>

          {detailError && <p role="alert" className="text-sm text-destructive">{t('loadError', { ns: 'contacts' })}</p>}
          {im?.channelsError && (
            <div role="alert" className="flex items-center gap-2 text-sm text-destructive">
              {t('platform.loadError', { ns: 'contacts' })}
              <Button variant="outline" size="sm" onClick={() => void im.reload()}>{t('refresh', { ns: 'common' })}</Button>
            </div>
          )}
          <MemberTableClock>
            <StandardTable
              fixedLayout
              pageIndex={pageIndex}
              pageSize={pageSize}
              setPaginationAction={setPagination}
              columns={columns}
              loading={isFetching}
              totalCount={members.pagination?.totalCount ?? 0}
              summaryDescription={t('memberFound', {
                ns: 'member',
                count: members.pagination?.totalCount ?? 0,
              })}
              data={members.data ?? []}
              pageCount={members.pagination?.totalPages ?? 0}
            />
          </MemberTableClock>
          {activeContact && (
            <ChangeIdentityDialog
              key={`${activeContact.id}:${activePlatform?.channelId}`}
              contact={activeContact}
              platform={activePlatform}
              onClose={() => setActiveContact(null)}
              onCloseAutoFocus={(event) => {
                event.preventDefault()
                actionButtons.current.get(activeContact.id)?.focus()
              }}
              onSave={saveBinding}
            />
          )}
          <EditMemberGroupDialog />
          <SCIMSyncDialog open={openSCIMSyncDialog} onOpenChange={setOpenSCIMSyncDialog} />
        </>
      </div >
    </>
  )
}
