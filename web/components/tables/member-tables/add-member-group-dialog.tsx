'use client'

import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { ScrollArea } from '@/components/ui/scroll-area'
import React, { useCallback, useMemo, useRef, useState } from 'react'
import { Input } from '@/components/ui/input'
import { LucideFolderTree } from 'lucide-react'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { toast } from 'sonner'
import { Label } from '@/components/ui/label'
import { ReactSortable } from 'react-sortablejs'
import { useCreateNewGroups, useDeleteGroups, useGetRootGroups, useUpdateGroups } from '@/services/groups'
import type { Subject_GroupData } from '@/server/api/enterprise'
import Loading from '@/components/loading'
import { useTranslation } from 'react-i18next'
import { useDebounceFn } from 'ahooks'
import { useGlobalStore } from '@/context/global-context'

export default function AddMemberGroupDialog() {
  const { t } = useTranslation()
  return <Dialog>
    <DialogTrigger asChild>
      <Button variant="outline">{t('manageButton', { ns: 'group' })}</Button>
    </DialogTrigger>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('manageDialog.title', { ns: 'group' })}</DialogTitle>
        <DialogDescription>
          {t('manageDialog.description', { ns: 'group' })}
        </DialogDescription>
      </DialogHeader>
      <GroupDragAndSort />
      <DialogFooter className='h-9'>
        <AddGroup />
      </DialogFooter>
    </DialogContent>
  </Dialog>
}

type GroupDragAndSortData = Omit<Subject_GroupData, 'id'> & { id: string | number }
function GroupDragAndSort() {
  const { t } = useTranslation()
  const { isPending, data: rootGroups } = useGetRootGroups()
  const { isPending: isUpdating, mutateAsync: updateGroups } = useUpdateGroups()
  const bottomElementRef = useRef<HTMLDivElement>(null)
  const [groupsDraft, setGroupsDraft] = useState<GroupDragAndSortData[]>()
  const rootGroupList = useMemo(() => (rootGroups?.groups ?? []) as GroupDragAndSortData[], [rootGroups?.groups])
  const groups = useMemo(() => groupsDraft ?? rootGroupList, [groupsDraft, rootGroupList])
  const [showDelete, setShowDelete] = useState(false)

  const [currentGroup, setCurrentGroup] = useState<GroupDragAndSortData>()

  const handleSortableListUpdate = useCallback(async () => {
    await updateGroups({
      groups: groups.map(g => ({
        id: `${g.id}`,
        name: g.name,
      })),
    })
    setGroupsDraft(undefined)
    toast.success(t('manageDialog.modifyTip', { ns: 'group' }))
  }, [groups, updateGroups, t])
  const { run: debounceSubmitSortableList } = useDebounceFn(() => {
    handleSortableListUpdate()
  }, { wait: 300 })
  const handleGroupsChange = useCallback((nextGroups: GroupDragAndSortData[]) => {
    const matchesRootGroups = nextGroups.length === rootGroupList.length
      && nextGroups.every((group, index) => group.id === rootGroupList[index].id && group.name === rootGroupList[index].name)
    setGroupsDraft(matchesRootGroups ? undefined : nextGroups)
  }, [rootGroupList])
  if (isPending)
    return <div className='flex items-center justify-center'><Loading /></div>
  return <ScrollArea className='max-h-[540px] min-h-64 border-t border-b border-gray-100'>
    <div className='flex flex-col gap-1'>
      <ReactSortable list={groups} setList={handleGroupsChange} onUpdate={debounceSubmitSortableList}
        disabled={isUpdating}
        direction='vertical'
        handle='.drag-handle'
        ignore='.drag-ignore'
        draggable='.drag-item'
        ghostClass='draggable-ghost-class'
        dragClass='draggable-drag-class'
        chosenClass='draggable-chosen-class' className='flex flex-col gap-1'>
        {groups.map(group => <GroupItem key={group.id} group={group} onDelete={() => {
          setCurrentGroup(group)
          setShowDelete(true)
        }} />)}
      </ReactSortable>
    </div>
    <div ref={bottomElementRef}></div>
    {showDelete && <DeleteGroup group={currentGroup} onDelete={() => setShowDelete(false)} onCancel={() => setShowDelete(false)} />}
  </ScrollArea>
}

type GroupItemProps = {
  group: GroupDragAndSortData
  onDelete?: () => void
}
function GroupItem(props: GroupItemProps) {
  const { group, onDelete } = props
  const { t } = useTranslation()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const [edit, setEdit] = useState(false)
  const preDeleteCheck = useCallback(() => {
    if (group.groupSize !== 0) {
      toast.warning(t('manageDialog.memberNotEmpty', { ns: 'group' }))
      return
    }
    onDelete?.()
  }, [onDelete, group, t])

  const [input, setInput] = useState(group.name)
  const { isPending, mutateAsync: updateGroup } = useUpdateGroups()
  const handleUpdate = useCallback(async () => {
    if (!group || !input)
      return
    await updateGroup({
      groups: [{
        id: `${group.id}`,
        name: input,
      }],
    })
    toast.success(t('manageDialog.modifyTip', { ns: 'group' }))
    setEdit(false)
  }, [updateGroup, group, input, t])
  if (edit) {
    return <div className='flex h-9 items-center justify-between gap-x-2 px-2 py-1'>
      <Avatar className='h-6 w-6'>
        <AvatarFallback className='bg-primary text-white'>
          <LucideFolderTree className='h-3 w-4 shrink-0' />
        </AvatarFallback>
      </Avatar>
      <Input value={input} className='h-8 grow' onChange={e => setInput(e.target.value)} />
      <div className='flex shrink-0 items-center gap-x-2'>
        <Button size='sm' disabled={isPending || !input} onClick={handleUpdate}>{t('save', { ns: 'common' })}</Button>
        <Button variant='secondary' size='sm' onClick={() => {
          setEdit(false)
          setInput(group.name)
        }}>{t('cancel', { ns: 'common' })}</Button>
      </div>
    </div>
  }
  else {
    return <div className='drag-item'>
      <div className='group flex h-9 items-center justify-between gap-x-2 rounded-sm px-2 py-1 hover:bg-gray-100'>
        <Avatar className='drag-ignore flex h-6 w-6 items-center justify-center'>
          <AvatarFallback>
            <LucideFolderTree className='h-3 w-4 shrink-0' />
          </AvatarFallback>
        </Avatar>
        <p className='drag-handle h-8 grow cursor-grab system-sm leading-8 text-muted-foreground active:cursor-grabbing'>{group.name}({group.groupSize})</p>
        {!scimSettings.enabled && <div className='drag-ignore hidden shrink-0 items-center gap-x-2 group-hover:flex'>
          <Button variant='link' size='sm' onClick={() => {
            setEdit(true)
          }}>{t('edit', { ns: 'common' })}</Button>
          <Button variant='link' className='text-destructive' size='sm' onClick={() => {
            preDeleteCheck()
          }}>{t('delete', { ns: 'common' })}</Button>
        </div>}
      </div>
    </div>
  }
}

function AddGroup() {
  const { t } = useTranslation()
  const scimSettings = useGlobalStore(s => s.scimSettings)
  const [add, setAdd] = useState(false)
  const { isPending, mutateAsync: createNewGroup } = useCreateNewGroups()
  const [input, setInput] = useState('')
  const handleSave = useCallback(async () => {
    await createNewGroup({ groups: [{ name: input }] })
    setInput('')
    toast.success(t('manageDialog.createTip', { ns: 'group' }))
    setAdd(false)
  }, [createNewGroup, input, t])

  const handleCancel = useCallback(() => {
    setAdd(false)
    setInput('')
  }, [])
  if (add) {
    return <div className='flex w-full items-center gap-x-2'>
      <Input value={input} className='h-8 grow' onChange={e => setInput(e.target.value)} />
      <div className='flex items-center gap-x-2'>
        <Button disabled={isPending || !input} size='sm' onClick={handleSave}>{t('save', { ns: 'common' })}</Button>
        <Button variant='secondary' size='sm' onClick={handleCancel}>{t('cancel', { ns: 'common' })}</Button>
      </div>
    </div>
  }
  else {
    return <div className='flex w-full items-center justify-between gap-x-2'>
      {scimSettings.enabled ? <div></div> : <Button size='sm' onClick={() => setAdd(true)}>{t('add', { ns: 'common' })}</Button>}
      <div className='flex shrink-0 items-center gap-x-2'>
        <DialogClose asChild>
          <Button variant='secondary'>{t('close', { ns: 'common' })}</Button>
        </DialogClose>
      </div>
    </div>
  }
}

type DeleteGroupProps = {
  group?: GroupDragAndSortData
  onCancel?: () => void
  onDelete: () => void
}
function DeleteGroup(props: DeleteGroupProps) {
  const { group, onDelete, onCancel } = props
  const { t } = useTranslation()
  const [open, setOpen] = useState(true)
  const [input, setInput] = useState('')

  const { isPending, mutateAsync: deleteGroup } = useDeleteGroups()
  const handleDelete = useCallback(async () => {
    if (!group)
      return
    await deleteGroup({ groupIds: [`${group.id}`] })
    toast.success(t('deleteDialog.deleteTip', { ns: 'group' }))
    onDelete?.()
  }, [deleteGroup, onDelete, group, t])

  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t('deleteDialog.title', { ns: 'group' })}</DialogTitle>
        <DialogDescription>
          {t('deleteDialog.description', { ns: 'group' })}
        </DialogDescription>
      </DialogHeader>
      <Label>{t('deleteDialog.inputDelete', { ns: 'group' })}</Label>
      <Input value={input} className='mb-2' onChange={e => setInput(e.target.value)} />
      <DialogFooter>
        <DialogClose asChild>
          <Button variant='secondary' onClick={onCancel}>{t('cancel', { ns: 'common' })}</Button>
        </DialogClose>
        <Button disabled={input !== 'DELETE' || isPending} variant='destructive' onClick={handleDelete}>{t('delete', { ns: 'common' })}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
