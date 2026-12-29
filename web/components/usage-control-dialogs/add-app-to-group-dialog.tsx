'use client'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import Input from '@/components/base/input'
import { Filter } from 'lucide-react'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Checkbox } from '@/components/ui/checkbox'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useAddGroupApps, useSearchApps } from '@/services/usage-control'
import { toast } from 'sonner'

type OtherApp = {
  id: string
  name: string
  workspace: string
  status: string
  createdBy: string
}

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  resourceGroupName: string
  resourceGroupId: string
}

export function AddAppToGroupDialog({
  open, onOpenChange,
  resourceGroupName,
  resourceGroupId,
}: Props) {
  const { t } = useTranslation()
  const [searchTerm, setSearchTerm] = useState('')
  const [selectedWorkspace, setSelectedWorkspace] = useState<string>('all')
  const [selectedApps, setSelectedApps] = useState<Set<string>>(new Set())

  const { data: availableApps = [], isLoading: isSearching } = useSearchApps(
    resourceGroupId,
    searchTerm,
    selectedWorkspace === 'all' ? undefined : selectedWorkspace,
  )

  const addGroupApps = useAddGroupApps()

  const filteredApps = useMemo(() => {
    return availableApps
  }, [availableApps])

  const workspaces = useMemo(() => {
    const wsSet = new Set(availableApps.map(app => app.workspace).filter(Boolean))
    return Array.from(wsSet).sort()
  }, [availableApps])

  const handleToggleApp = (appId: string) => {
    setSelectedApps((prev) => {
      const newSet = new Set(prev)
      if (newSet.has(appId))
        newSet.delete(appId)
      else
        newSet.add(appId)

      return newSet
    })
  }

  const handleConfirm = async () => {
    try {
      await addGroupApps.mutateAsync({
        resourceGroupId,
        appIds: Array.from(selectedApps),
      })
      toast.success(t('addSuccess', { ns: 'common' }))
      setSelectedApps(new Set())
      setSearchTerm('')
      setSelectedWorkspace('all')
      onOpenChange(false)
    }
    catch (error) {
      console.error('添加应用失败:', error)
    }
  }

  const handleCancel = () => {
    setSelectedApps(new Set())
    setSearchTerm('')
    setSelectedWorkspace('all')
    onOpenChange(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[600px]">
        <DialogHeader>
          <DialogTitle>{t('addAppToGroup', { ns: 'usageControl' })}</DialogTitle>
          <p className="text-sm text-muted-foreground">
            {t('addAppToGroupDescription', {
              ns: 'usageControl',
              resourceName: resourceGroupName,
            })}
          </p>
        </DialogHeader>

        <div className="border-t" />

        <div className="flex items-center justify-between
   gap-4">
          <Input
            showLeftIcon
            wrapperClassName="associated-apps-search"
            placeholder={t('searchApps', { ns: 'usageControl' })}
            value={searchTerm}
            onChange={e => setSearchTerm(e.target.value)}
            className="w-full border-0 bg-[rgb(240,242,246)]"
          />
          <Select value={selectedWorkspace} onValueChange={setSelectedWorkspace}>
            <SelectTrigger className="w-[110px]">
              <Filter className="h-4 w-4 text-gray-500" />
              <SelectValue placeholder="全部" />
            </SelectTrigger>
            <SelectContent position="popper" align="end">
              <SelectItem value="all">{t('all', { ns: 'usageControl' })}</SelectItem>
              {workspaces.map(ws => (
                <SelectItem key={ws} value={ws}>
                  {ws}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <ScrollArea className="max-h-[300px] rounded-md">
          {filteredApps.map(app => (
            <div key={app.id} className="flex cursor-pointer items-center gap-3 p-3 last:border-b-0 hover:bg-gray-50"
              onClick={() => handleToggleApp(app.id)}>
              <Checkbox
                checked={selectedApps.has(app.id)}
              />
              <div className="flex size-8 shrink-0 items-center justify-center rounded-full bg-[rgb(0,148,152)] text-sm font-medium text-white">
                {app.name.charAt(0)}
              </div>
              <div className="flex-1">
                <div className="text-sm font-medium">{app.name}</div>
                <div className="text-xs text-gray-400">Created By {app.createdBy}</div>
              </div>
              <div className="text-sm text-gray-500">
                {app.workspace}
              </div>
            </div>
          ))}
          {filteredApps.length === 0 && !isSearching && (
            <div className="p-8 text-center text-gray-400">{t('noApps', { ns: 'usageControl' })}</div>
          )}
        </ScrollArea>

        <DialogFooter className="flex w-full justify-between">
          <div className="mr-auto ml-4 text-sm text-gray-500">
            {t('selectedAppsCount', {
              ns: 'usageControl',
              count: selectedApps.size,
            })}
          </div>
          <div className="flex gap-2">
            <Button variant="secondary"
              onClick={handleCancel}
              disabled={addGroupApps.isPending}>
              {t('cancel', { ns: 'common' })}
            </Button>
            <Button onClick={handleConfirm}
              disabled={selectedApps.size === 0 || addGroupApps.isPending}>
              {addGroupApps.isPending ? t('adding', { ns: 'common' }) : t('confirm', { ns: 'common' })}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
