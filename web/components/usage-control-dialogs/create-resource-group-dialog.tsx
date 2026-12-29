'use client'

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { useCreateResourceGroup } from '@/services/usage-control'
import { toast } from 'sonner'

export function CreateResourceGroupDialog() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const createResourceGroup = useCreateResourceGroup()

  const handleSubmit = async () => {
    try {
      await createResourceGroup.mutateAsync({
        name,
        description,
      })
      toast.success(t('createSuccess', { ns: 'common' }))
      setOpen(false)
      setName('')
      setDescription('')
    }
    catch (error) {
      console.error('创建资源组失败:', error)
    }
  }

  const handleCancel = () => {
    setOpen(false)
    setName('')
    setDescription('')
  }

  const isLoading = createResourceGroup.isPending

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button className="h-8 px-2 text-xs font-normal">{t('createResourceGroup', { ns: 'usageControl' })}</Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle>{t('createResourceGroup', { ns: 'usageControl' })}</DialogTitle>
          <DialogDescription>
            {t('createResourceGroupDescription', { ns: 'usageControl' })}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="space-y-2">
            <Label htmlFor="name">
              {t('resourceGroupName', { ns: 'usageControl' })}
              <span className="ml-0.5 text-red-500">*</span>
            </Label>
            <Input
              id="name"
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder={t('resourceGroupNamePlaceholder', { ns: 'usageControl' })}
              className="border-0 bg-[rgb(247,248,250)]"
              disabled={isLoading}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="description">
              {t('resourceGroupDescription', { ns: 'usageControl' })}
            </Label>
            <Textarea
              id="description"
              value={description}
              onChange={e => setDescription(e.target.value)}
              placeholder={t('resourceGroupDescriptionPlaceholder', { ns: 'usageControl' })}
              rows={3}
              disabled={isLoading}
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="secondary" onClick={handleCancel} disabled={isLoading}>
            {t('cancel', { ns: 'common' })}
          </Button>
          <Button onClick={handleSubmit} disabled={!name || isLoading}>
            {isLoading ? t('creating', { ns: 'common' }) : t('confirm', { ns: 'common' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
