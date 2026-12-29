'use client'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { use, useCallback } from 'react'
import { useRouter } from 'next/navigation'
import ToolsPage from './tools/index'
import ModelsPage from './models/index'
import DistributeCredential from '@/components/tables/credential-tables/components/distribute-credential-dialog'
import DeleteCredentialDialog from '@/components/tables/credential-tables/components/delete-credential-dialog'
import { useTranslation } from 'react-i18next'
import ErrorDialog from '@/components/tables/credential-tables/components/error-dialog'

type CredentialsPageProps = {
  params: Promise<{ type: 'tools' | 'models' }>
}

export default function CredentialsPage({ params }: CredentialsPageProps) {
  const { type } = use(params)
  const router = useRouter()
  const { t } = useTranslation()

  const handleTabChange = useCallback((v: string) => {
    router.replace(`/dashboard/credentials/${v}`)
  }, [router])

  return <>
    <Tabs defaultValue={type} className="w-full" onValueChange={handleTabChange}>
      <div className='flex items-center justify-between'>
        <TabsList>
          <div className='flex items-center'>
            <TabsTrigger value="tools">{t('tools', { ns: 'credentials' })}</TabsTrigger>
            <TabsTrigger value="models">{t('models', { ns: 'credentials' })}</TabsTrigger>
          </div>
        </TabsList>
      </div>
      <TabsContent value='tools'>
        <ToolsPage />
      </TabsContent>
      <TabsContent value='models'>
        <ModelsPage />
      </TabsContent>
    </Tabs>
    <DistributeCredential type={type} />
    <DeleteCredentialDialog type={type} />
    <ErrorDialog />
  </>
}
