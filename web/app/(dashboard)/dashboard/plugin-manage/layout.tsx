'use client'
import Loading from '@/components/loading'
import { usePluginManageStore } from '@/components/tables/plugin-manage-table/store'
import { useListFeatures } from '@/services/plugin-manage'
import { useEffect } from 'react'

export default function PluginManageLayout({
  children,
}: {
  children: React.ReactNode
}) {
  const { data: features, isPending } = useListFeatures()
  const setFeatures = usePluginManageStore(s => s.setFeatures)
  useEffect(() => {
    if (features)
      setFeatures(features)
  }, [features, setFeatures])
  if (isPending)
    return <div className='flex h-32 items-center justify-center'><Loading /></div>
  return children
}
