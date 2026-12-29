'use client'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { Check, ChevronsUpDown, LucideX } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useMemberStore } from '../store'
import { useGetRootGroups } from '@/services/groups'
import Loading from '@/components/loading'
import type { Subject_GroupData } from '@/server/api/enterprise'
import { useGetJoinedGroups, useUpdateJoinedGroups } from '@/services/members'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

export default function EditMemberGroupDialog() {
  const { t } = useTranslation()
  const open = useMemberStore(state => state.showEditMemberGroupDialog)
  const setOpen = useMemberStore(state => state.setShowEditMemberGroupDialog)
  const member = useMemberStore(s => s.member)
  const [selectGroupsDraft, setSelectGroupsDraft] = useState<Subject_GroupData[]>()
  const { isPending: isGettingJoinedGroups, data: joinedGroups } = useGetJoinedGroups(member?.account?.id)
  const selectGroups = useMemo(() => selectGroupsDraft ?? joinedGroups?.groups ?? [], [joinedGroups?.groups, selectGroupsDraft])
  const handleGroupChange = useCallback((group: Subject_GroupData) => {
    setSelectGroupsDraft(s => [...(s ?? selectGroups), group])
  }, [selectGroups])
  const { isPending, mutateAsync: updateJoinedGroups } = useUpdateJoinedGroups()

  const handleConfirm = useCallback(async () => {
    if (!member) return
    await updateJoinedGroups({
      accountId: member.account!.id,
      groupIds: selectGroups.map(g => g.id!),
    })
    toast.success(t('editGroupDialog.modifySuccessTip', { ns: 'member' }))
    setSelectGroupsDraft(undefined)
    setOpen(false)
  }, [selectGroups, updateJoinedGroups, setOpen, member, t])

  const handleRemoveGroup = useCallback((groupId: Subject_GroupData['id']) => {
    setSelectGroupsDraft(s => (s ?? selectGroups).filter(g => g.id !== groupId))
  }, [selectGroups])

  const handleOpenChange = useCallback((value: boolean) => {
    setOpen(value)
    if (!value)
      setSelectGroupsDraft(undefined)
  }, [setOpen])

  return <Dialog open={open} onOpenChange={handleOpenChange}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('editGroupDialog.title', { ns: 'member' })}</DialogTitle>
        <DialogDescription>
          {t('editGroupDialog.description', { ns: 'member' })}
        </DialogDescription>
      </DialogHeader>
      {isGettingJoinedGroups && <Loading />}
      {!isGettingJoinedGroups && <div className='flex flex-wrap items-center gap-2'>
        {selectGroups.map(group => (<Badge key={group.id}>
          <span>{group.name}</span>
          <button
            type='button'
            aria-label={t('editGroupDialog.removeGroup', {
              ns: 'member',
              groupName: group.name,
            })}
            className='ml-2 flex h-4 w-4 cursor-pointer items-center justify-center border-0 bg-transparent p-0'
            onClick={() => { handleRemoveGroup(group.id) }}
          >
            <LucideX className='h-3 w-3' aria-hidden='true' />
          </button>
        </Badge>))}
        <GroupComboBox selectedGroups={selectGroups} onChange={handleGroupChange} />
      </div>}
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary'>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button disabled={isPending} onClick={handleConfirm}>{t('save', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

type GroupComboBoxProps = {
  selectedGroups: Subject_GroupData[]
  onChange: (group: Subject_GroupData) => void
}
function GroupComboBox(props: GroupComboBoxProps) {
  const { selectedGroups, onChange } = props
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { isPending, data: ret } = useGetRootGroups()

  return <Popover modal open={open} onOpenChange={setOpen}>
    <PopoverTrigger asChild>
      {
        isPending ? <Loading />
          : <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            className="h-6 justify-between text-xs"
          >
            <span>{t('editGroupDialog.selectGroup', { ns: 'member' })}</span>
            <ChevronsUpDown className="opacity-50" />
          </Button>
      }
    </PopoverTrigger>
    <PopoverContent className="w-[200px] p-0">
      <Command>
        <CommandInput placeholder={t('editGroupDialog.searchPlaceholder', { ns: 'member' })} className="h-9" />
        <CommandList>
          <CommandEmpty>{t('editGroupDialog.noGroupFound', { ns: 'member' })}</CommandEmpty>
          <CommandGroup>
            {ret?.groups?.map((group) => {
              const isChecked = selectedGroups.findIndex(sg => sg.id === group.id) !== -1
              return (
                <CommandItem
                  key={group.id}
                  value={group.name}
                  onSelect={(currentValue) => {
                    if (isChecked)
                      return
                    const sg = ret.groups!.find(g => g.name === currentValue)!
                    onChange?.(sg)
                  }}
                >
                  {group.name}
                  <Check
                    className={cn(
                      'ml-auto',
                      isChecked ? 'opacity-100' : 'opacity-0',
                    )}
                  />
                </CommandItem>
              )
            }) ?? null}
          </CommandGroup>
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
}
