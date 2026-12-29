'use client'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../ui/card'
import { useBrandingStore } from './branding-store'

export default function BrandingInfo() {
  const { t } = useTranslation()
  const brandingInfo = useBrandingStore(s => s.brandingInfo)

  return <div className='space-y-4'>
    <Card className='w-[660px]'>
      <CardHeader>
        <CardTitle>{t('application.title', { ns: 'branding' })}</CardTitle>
        <CardDescription>
          <p>{t('application.description', { ns: 'branding' })}</p>
        </CardDescription>
      </CardHeader>
      <CardContent>
        <span>{brandingInfo.applicationTitle}</span>
      </CardContent>
    </Card>
    <Card className='w-[660px]'>
      <CardHeader>
        <CardTitle>{t('loginPageLogo.title', { ns: 'branding' })}</CardTitle>
        <CardDescription>
          <p>{t('loginPageLogo.usageDescription', { ns: 'branding' })}</p>
          <p>{t('loginPageLogo.requirementsDescription', { ns: 'branding' })}</p>
        </CardDescription>
      </CardHeader>
      <CardContent>
        {brandingInfo.loginPageLogo && <img src={brandingInfo.loginPageLogo} alt="login page logo" className='h-10 w-auto object-cover' />}
      </CardContent>
    </Card>
    <Card className='w-[660px]'>
      <CardHeader>
        <CardTitle>{t('workspaceLogo.title', { ns: 'branding' })}</CardTitle>
        <CardDescription>
          <p>{t('workspaceLogo.usageDescription', { ns: 'branding' })}</p>
          <p>{t('workspaceLogo.requirementsDescription', { ns: 'branding' })}</p>
        </CardDescription>
      </CardHeader>
      <CardContent>
        {brandingInfo.workspaceLogo && <img src={brandingInfo.workspaceLogo} alt="workspace logo" className='h-10 w-auto object-cover' />}
      </CardContent>
    </Card>
    <Card className='w-[660px]'>
      <CardHeader>
        <CardTitle>{t('favicon.title', { ns: 'branding' })}</CardTitle>
        <CardDescription>
          <p>{t('favicon.usageDescription', { ns: 'branding' })}</p>
          <p>{t('favicon.requirementsDescription', { ns: 'branding' })}</p>
        </CardDescription>
      </CardHeader>
      <CardContent>
        {brandingInfo.favicon && <img src={brandingInfo.favicon} alt="favicon" className='h-10 w-auto object-cover' />}
      </CardContent>
    </Card>
  </div>
}
