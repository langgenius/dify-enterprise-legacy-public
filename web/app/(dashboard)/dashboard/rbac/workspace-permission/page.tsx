'use client'

import { useMemo, useState } from 'react'
import type { PaginationState } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import BreadCrumb from '@/components/breadcrumb'
import { getColumns } from '@/components/rbac/roles/columns'
import { CreateRoleDialog, CreateRoleDialogButton } from '@/components/rbac/roles/create-role-dialog'
import DeleteRoleDialog from '@/components/rbac/roles/delete-role-dialog'
import { Heading } from '@/components/ui/heading'
import { StandardTable } from '@/components/base/standard-table'
import { useRoleTemplates } from '@/services/rbac'
import type { Role } from '@/types/rbac'
import { useI18N } from '@/context/i18n'
import { getAccessControlTemplateLanguage } from '@/i18n/languages'

export default function WorkspacePermissionPage() {
  const { t } = useTranslation()
  const { locale } = useI18N()
  const language = useMemo(() => getAccessControlTemplateLanguage(locale), [locale])
  const [dialogOpen, setDialogOpen] = useState(false)
  const [detailRole, setDetailRole] = useState<Role | null>(null)
  const [removeRole, setRemoveRole] = useState<Role | null>(null)
  const [{ pageIndex, pageSize }, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const { data: roles, isFetching } = useRoleTemplates({
    pageNumber: pageIndex + 1,
    resultsPerPage: pageSize,
    reverse: true,
    language,
  })

  const sortedRoles = useMemo(() => {
    return [...(roles.data ?? [])].sort((a, b) => {
      return Number(b.isBuiltin === true) - Number(a.isBuiltin === true)
    })
  }, [roles.data])

  const breadcrumbItems = [
    {
      title: 'WorkspacePermission',
      link: '/dashboard/rbac/workspace-permission',
    },
  ]

  const columns = getColumns(t, {
    onDetail: (role) => {
      setDetailRole(role)
    },
    onRemove: setRemoveRole,
  })

  return (
    <div className="rbac-roles-page flex-1 space-y-4 p-4 pt-6 md:p-8 md:pb-4">
      <BreadCrumb items={breadcrumbItems} />

      <div className="flex items-start justify-between">
        <Heading
          title={t('workspacePermission.title', {
            ns: 'rbac',
          })}
          description={t('workspacePermission.description', {
            ns: 'rbac',
          })}
        />
      </div>
      <div className="mt-8 flex items-center justify-between text-lg font-bold" style={{ color: 'rgb(53,64,83)' }}>
        {t('workspacePermission.sectionTitle', { ns: 'rbac' })}
        <CreateRoleDialogButton onClick={() => setDialogOpen(true)} />
      </div>
      <StandardTable
        pageIndex={pageIndex}
        pageSize={pageSize}
        setPaginationAction={setPagination}
        columns={columns}
        loading={isFetching}
        totalCount={roles.pagination?.totalCount ?? 0}
        summaryDescription={t('rolesFound', {
          ns: 'rbac',
          count: roles.pagination?.totalCount ?? 0,
        })}
        data={sortedRoles}
        pageCount={roles.pagination?.totalPages ?? 0}
      />
      {dialogOpen
        ? <CreateRoleDialog open onOpenChange={setDialogOpen} templateMode />
        : null}
      {detailRole
        ? (
          <CreateRoleDialog
            open
            mode="detail"
            templateMode
            initialRole={detailRole}
            onOpenChange={(open) => {
              if (!open)
                setDetailRole(null)
            }}
          />
        )
        : null}
      <DeleteRoleDialog
        isOpen={!!removeRole}
        role={removeRole}
        templateMode
        onClose={() => setRemoveRole(null)}
      />
    </div>
  )
}
