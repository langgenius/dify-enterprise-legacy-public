import type { RefObject } from 'react'
import { Loader2 } from 'lucide-react'
import Link from 'next/link'
import { memo, useCallback, useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { ScrollArea } from '@/components/ui/scroll-area'
import { getAccessControlTemplateLanguage } from '@/i18n/languages'
import type { AccountInWorkspace, MemberWorkspace } from '@/server/api/enterprise'
import { useMemberWorkspaces } from '@/services/members'
import { useHoverPopover } from './use-hover-popover'

type WorkspaceHoverCardProps = {
  accountId?: string
  workspaces: AccountInWorkspace[]
}

function renderWorkspaceMeta(workspace: MemberWorkspace, rbacEnabled: boolean) {
  if (rbacEnabled) {
    const roles = (workspace.rbacRoles ?? []).filter(role => Boolean(role?.name?.trim()))
    if (roles.length === 0)
      return null

    return (
      <span className="mt-1 flex max-w-full min-w-0 flex-wrap gap-1">
        {roles.map((role, roleIndex) => (
          <Badge
            key={role.id ?? `${role.name}-${roleIndex}`}
            variant="secondary"
            className="max-w-full min-w-0 shrink text-xs font-normal wrap-anywhere whitespace-normal"
          >
            {role.name}
          </Badge>
        ))}
      </span>
    )
  }

  const legacyRole = workspace.role?.trim()
  if (!legacyRole)
    return null

  return <span className="text-xs text-muted-foreground">{legacyRole}</span>
}

type WorkspaceHoverCardBodyProps = {
  accountId?: string
  summaryWorkspaces: AccountInWorkspace[]
  contentRef: RefObject<HTMLDivElement | null>
  firstLinkRef: RefObject<HTMLAnchorElement | null>
  focusIntent: boolean
  onRequestContentFocus: () => boolean
  onFocusHandled: () => void
}

function WorkspaceHoverCardBody({
  accountId,
  summaryWorkspaces,
  contentRef,
  firstLinkRef,
  focusIntent,
  onRequestContentFocus,
  onFocusHandled,
}: WorkspaceHoverCardBodyProps) {
  const { t, i18n } = useTranslation('member')
  const retryButtonRef = useRef<HTMLButtonElement>(null)
  const setRetryButtonRef = useCallback((node: HTMLButtonElement | null) => {
    retryButtonRef.current = node
    if (!node)
      return
    if (document.activeElement === contentRef.current)
      node.focus()
    return () => {
      retryButtonRef.current = null
      if (document.activeElement === node && onRequestContentFocus())
        contentRef.current?.focus({ preventScroll: true })
    }
  }, [contentRef, onRequestContentFocus])
  const language = getAccessControlTemplateLanguage(i18n.language)
  const { data, status, fetchStatus, isPending, isFetching, isError, refetch } = useMemberWorkspaces(
    accountId,
    language,
    true,
  )

  const hasAccountId = Boolean(accountId)
  const showLoading = hasAccountId && ((isPending && fetchStatus === 'fetching') || (isFetching && !data))
  const showError = hasAccountId && !showLoading && (isError || (isPending && fetchStatus === 'paused'))
  const detailWorkspaces: MemberWorkspace[] = hasAccountId
    ? (data?.workspaces ?? [])
    : summaryWorkspaces.map(workspace => ({
      workspaceId: workspace.workspaceId,
      workspaceName: workspace.workspaceName,
      role: '',
      rbacRoles: [],
    }))
  const rbacEnabled = Boolean(data?.rbacEnabled)
  const showEmpty = !showLoading && !showError && (!hasAccountId || status === 'success') && detailWorkspaces.length === 0
  const showList = !showLoading && !showError && detailWorkspaces.length > 0
  const firstLinkIndex = detailWorkspaces.findIndex(workspace => Boolean(workspace.workspaceId))

  useEffect(() => {
    if (showLoading)
      return

    const activeElement = document.activeElement
    const hasContainerFocus = Boolean(
      contentRef.current && activeElement === contentRef.current,
    )
    if (!focusIntent && !hasContainerFocus)
      return

    const focusWithinPopover = Boolean(
      contentRef.current && activeElement && contentRef.current.contains(activeElement),
    )
    const canMoveFocus = focusWithinPopover || activeElement === null || activeElement === document.body
    if (!canMoveFocus) {
      if (focusIntent)
        onFocusHandled()
      return
    }

    if (showError) {
      if (retryButtonRef.current) {
        retryButtonRef.current.focus()
        onFocusHandled()
      }
      return
    }

    if (showList && firstLinkRef.current) {
      firstLinkRef.current.focus()
      onFocusHandled()
      return
    }

    if (showEmpty || (showList && !firstLinkRef.current)) {
      contentRef.current?.focus({ preventScroll: true })
      onFocusHandled()
    }
  }, [contentRef, focusIntent, showLoading, showError, showList, showEmpty, firstLinkRef, onFocusHandled])

  if (showLoading) {
    return (
      <div role="status" className="flex items-center gap-2 px-2 py-3 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" aria-hidden="true" />
        <span>{t('workspaceRoles.loading')}</span>
      </div>
    )
  }

  if (showError) {
    return (
      <div role="alert" className="flex items-center justify-between gap-2 px-2 py-2 text-sm">
        <span className="text-destructive">{t('workspaceRoles.loadFailed')}</span>
        <Button
          ref={setRetryButtonRef}
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            onRequestContentFocus()
            void refetch()
          }}
        >
          {t('workspaceRoles.retry')}
        </Button>
      </div>
    )
  }

  if (showEmpty) {
    return (
      <div className="px-2 py-2 text-sm text-muted-foreground">
        {t('workspaceRoles.empty')}
      </div>
    )
  }

  return (
    <ScrollArea className="[&_[data-slot=scroll-area-viewport]]:max-h-[min(18rem,calc(var(--radix-popover-content-available-height)-1rem))]">
      <ul className="space-y-1 p-0.5">
        {detailWorkspaces.map((workspace, index) => {
          const roleMeta = renderWorkspaceMeta(workspace, rbacEnabled)
          return (
            <li key={workspace.workspaceId ?? index}>
              {workspace.workspaceId ? (
                <Link
                  ref={index === firstLinkIndex ? firstLinkRef : undefined}
                  href={{
                    pathname: '/dashboard/workspaces',
                    query: { workspaceId: workspace.workspaceId },
                  }}
                  prefetch={false}
                  className="flex min-w-0 flex-col items-start rounded-md px-2 py-1 text-sm wrap-anywhere whitespace-normal hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary/60"
                >
                  <span>{workspace.workspaceName}</span>
                  {roleMeta}
                </Link>
              ) : (
                <div className="flex min-w-0 flex-col items-start rounded-md px-2 py-1 text-sm wrap-anywhere whitespace-normal">
                  <span>{workspace.workspaceName}</span>
                  {roleMeta}
                </div>
              )}
            </li>
          )
        })}
      </ul>
    </ScrollArea>
  )
}

function WorkspaceHoverCard({ accountId, workspaces }: WorkspaceHoverCardProps) {
  const { t } = useTranslation('member')
  const contentRef = useRef<HTMLDivElement>(null)
  const firstLink = useRef<HTMLAnchorElement>(null)
  const {
    open,
    focusIntent,
    requestContentFocus,
    clearFocusIntent,
    onOpenChange,
    triggerProps,
    contentProps,
  } = useHoverPopover(firstLink, {
    openDelay: 250,
    openOnFocusVisible: true,
    contentRef,
  })

  const [firstWorkspace] = workspaces
  if (!firstWorkspace)
    return null

  const extraCount = workspaces.length - 1

  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild {...triggerProps}>
        <Button
          variant="outline"
          className="h-auto w-full justify-between gap-2 px-2.5 py-1.5 text-left leading-5 font-normal"
        >
          <span className="min-w-0 truncate">{firstWorkspace.workspaceName}</span>
          {extraCount > 0 && (
            <>
              <Badge variant="secondary" aria-hidden="true" className="shrink-0 text-muted-foreground">
                +{extraCount}
              </Badge>
              <span className="sr-only">{t('workspaceRoles.moreCount', { count: extraCount })}</span>
            </>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        ref={contentRef}
        aria-label={t('table.Workspace - Role')}
        align="start"
        collisionPadding={8}
        className="w-80 max-w-(--radix-popover-content-available-width) p-2"
        {...contentProps}
      >
        {open && (
          <WorkspaceHoverCardBody
            accountId={accountId}
            summaryWorkspaces={workspaces}
            contentRef={contentRef}
            firstLinkRef={firstLink}
            focusIntent={focusIntent}
            onRequestContentFocus={requestContentFocus}
            onFocusHandled={clearFocusIntent}
          />
        )}
      </PopoverContent>
    </Popover>
  )
}

export default memo(WorkspaceHoverCard)
