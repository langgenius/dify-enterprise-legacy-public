'use client'

import type { ColumnDef } from '@tanstack/react-table'
import { CircleAlert } from 'lucide-react'
import type { Role } from '@/types/rbac'
import type { TFunction } from 'i18next'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

type GetColumnsOptions = {
  onDetail?: (role: Role) => void
  onRemove?: (role: Role) => void
}

function getBuiltinRoleDisplay(role: Role, t: TFunction) {
  const roleKey = role.roleKey

  if (role.isBuiltin === true && roleKey) {
    return {
      name: role.name ?? roleKey,
      description: role.description
        ? role.description
        : t(`presetRoles.${roleKey}.description`, {
          ns: 'rbac',
          defaultValue: '-',
        }),
    }
  }

  return {
    name: role.name ?? '',
    description: role.description ?? '-',
  }
}

export const getColumns = (t: TFunction, options?: GetColumnsOptions):
ColumnDef<Role>[] => {
  const columns: ColumnDef<Role>[] = [
    {
      accessorKey: 'name',
      header: t('table.Name', { ns: 'rbac' }),
      meta: { headerClassName: 'bg-muted' },
      cell: ({ row }) => {
        const { name } = getBuiltinRoleDisplay(row.original, t)
        return <span
          className="font-medium">{name}</span>
      },
    },
    {
      accessorKey: 'type',
      header: () => {
        return (
          <span className="inline-flex items-center gap-1.5">
            <span>{t('table.Type', { ns: 'rbac' })}</span>
            <Tooltip>
              <TooltipTrigger className="inline-flex h-4 w-4 items-center justify-center text-muted-foreground hover:text-foreground">
                <CircleAlert className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent sideOffset={6} className="whitespace-nowrap text-muted-foreground">
                {t('table.type.systemPresetTooltip', { ns: 'rbac' })}
              </TooltipContent>
            </Tooltip>
          </span>
        )
      },
      cell: ({ row }) => {
        const isBuiltin = row.original.isBuiltin
        if (!isBuiltin)
          return <span>{t('table.type.enterpriseCustom', { ns: 'rbac' })}</span>
        return <span>{t('table.type.systemPreset', { ns: 'rbac' })}</span>
      },
    },
    {
      accessorKey: 'description',
      header: t('table.Description', { ns: 'rbac' }),
      cell: ({ row }) => {
        const { description } = getBuiltinRoleDisplay(row.original, t)
        return <span className="block max-w-[180px] truncate text-muted-foreground sm:max-w-[260px] lg:max-w-[360px] xl:max-w-[520px]">{description}</span>
      },
    },
    {
      accessorKey: 'action',
      header: t('table.Action', { ns: 'rbac' }),
      cell: ({ row }) => {
        const canManage = row.original.isBuiltin !== true
        return (
          <div className="flex items-center gap-3">
            <button
              className="cursor-pointer text-blue-600 hover:text-blue-500"
              onClick={() => options?.onDetail?.(row.original)}
            >
              {t('table.Detail', { ns: 'rbac' })}
            </button>
            {canManage && options?.onRemove && (
              <button
                className="ml-2 cursor-pointer text-red-400 hover:text-red-600"
                onClick={() => options?.onRemove?.(row.original)}
              >
                {t('remove', { ns: 'common' })}
              </button>
            )}
          </div>
        )
      },
    },
  ]

  return columns
}
