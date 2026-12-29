'use client'
import React from 'react'
import Image from 'next/image'
import { useTranslation } from 'react-i18next'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import { Button } from '../ui/button'
import saml from './saml.png'
import oidc from './oidc.png'
import oauth2 from './oauth2.png'
import SamlDialog from './dialog/saml-dialog'
import OidcDialog from './dialog/oidc-dialog'
import Oauth2Dialog from './dialog/oauth2-dialog'

const NewIdentityProvider = () => {
  const { t } = useTranslation()
  const [openSamlDialog, setOpenSamlDialog] = React.useState(false)
  const [openOidcDialog, setOpenOidcDialog] = React.useState(false)
  const [openOauth2Dialog, setOpenOauth2Dialog] = React.useState(false)

  return (
    <>
      {openSamlDialog && (
        <SamlDialog
          open={openSamlDialog}
          setOpen={setOpenSamlDialog}
        />
      )}
      {openOidcDialog && (
        <OidcDialog
          open={openOidcDialog}
          setOpen={setOpenOidcDialog}
        />
      )}
      {openOauth2Dialog && (
        <Oauth2Dialog
          open={openOauth2Dialog}
          setOpen={setOpenOauth2Dialog}
        />
      )}
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button>
            {t('addProviderButton', { ns: 'authentication' })}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent className="w-56">
          <DropdownMenuItem
            onClick={() => {
              setOpenSamlDialog(true)
            }}
          >
            <Image src={saml} alt="SAML" width={25} height={25} />
            <span className="ml-5">
              {t('addProvider', {
                ns: 'authentication',
                type: 'SAML',
              })}
            </span>
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              setOpenOidcDialog(true)
            }}
          >
            <Image src={oidc} alt={'OIDC'} width={25} height={25} />
            <span className="ml-5">
              {t('addProvider', {
                ns: 'authentication',
                type: 'OIDC',
              })}
            </span>
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              setOpenOauth2Dialog(true)
            }}
          >
            <Image src={oauth2} alt={'OAuth2'} width={25} height={25} />
            <span className="ml-5">
              {t('addProvider', {
                ns: 'authentication',
                type: 'OAuth2',
              })}
            </span>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}

export default React.memo(NewIdentityProvider)
