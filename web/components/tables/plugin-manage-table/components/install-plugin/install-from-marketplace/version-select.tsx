import Loading from '@/components/loading'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useGetPluginVersionsFromMarketplace, useGetWorkspaceInstalledPluginVersions } from '@/services/plugin-manage'
import { useTranslation } from 'react-i18next'
import type { SelectProps } from '@radix-ui/react-select'
import { type FC, useEffect, useMemo, useRef, useState } from 'react'

type VersionSelectProps = Omit<SelectProps, 'onValueChange'> & {
  pluginId?: string,
  onValueChange: (value: {
    version: string,
    checksum: string
  }) => void
}

const VersionSelect: FC<VersionSelectProps> = ({ onValueChange, value, pluginId }) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { isLoading, data: versions, isFetchingNextPage, fetchNextPage } = useGetPluginVersionsFromMarketplace(pluginId, open)
  const { data: workspaceInstalledPluginVersions, isLoading: isWorkspaceInstalledPluginVersionsLoading } = useGetWorkspaceInstalledPluginVersions(pluginId)
  const anchorRef = useRef<HTMLDivElement>(null)

  const installedVersionMap = useMemo(() => {
    return workspaceInstalledPluginVersions?.plugins?.reduce((acc, plugin) => {
      acc[plugin.version!] = true
      return acc
    }, {} as Record<string, boolean>) ?? {}
  }, [workspaceInstalledPluginVersions?.plugins])

  useEffect(() => {
    if (!open) return
    const hasMore = false
    let observer: IntersectionObserver | undefined
    if (anchorRef.current) {
      observer = new IntersectionObserver((entries) => {
        if (entries[0].isIntersecting && !isFetchingNextPage && hasMore)
          fetchNextPage()
      }, { rootMargin: '4px' })
      observer.observe(anchorRef.current)
    }
    return () => observer?.disconnect()
  }, [isFetchingNextPage, fetchNextPage, anchorRef, versions, open])
  return <Select onValueChange={(v) => {
    const [, checksum] = v.split('@')
    onValueChange({
      version: v,
      checksum,
    })
  }} value={value} onOpenChange={setOpen}>
    <SelectTrigger className='w-full'>
      <SelectValue placeholder={t('installPlugin.installFromMarketplace.chooseVersion', { ns: 'pluginManage' })} />
    </SelectTrigger>
    <SelectContent>
      <ScrollArea>
        {(isLoading || isWorkspaceInstalledPluginVersionsLoading) && <Loading />}
        {versions?.pages?.map(page =>
          page.versions?.map(version =>
            <SelectItem key={version.version} disabled={installedVersionMap[version.version]} value={`${version.version}@${version.checksum}`}>
              {version.version}
            </SelectItem>,
          ),
        )}
        <div ref={anchorRef} className='mb-2 h-0'></div>
        {isFetchingNextPage && <Loading />}
      </ScrollArea>
    </SelectContent>
  </Select>
}
export default VersionSelect
