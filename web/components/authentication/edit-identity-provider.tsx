'use client'
import React from 'react'
import Image from 'next/image'
import { Trash } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '../ui/button'
import saml from './saml.png'
import oidc from './oidc.png'
import oauth2 from './oauth2.png'
import SamlDialog from './dialog/saml-dialog'
import OidcDialog from './dialog/oidc-dialog'
import DeleteIdentityProviderModal from './delete-identity-provider'
import Oauth2Dialog from './dialog/oauth2-dialog'
import { useAuthenticationStore } from './store'

const EditIdentityProvider = () => {
  const { t } = useTranslation()

  const [openDeleteIdentityProvider, setOpenDeleteIdentityProvider]
    = React.useState(false)

  const [openSamlDialog, setOpenSamlDialog] = React.useState(false)
  const [openOidcDialog, setOpenOidcDialog] = React.useState(false)
  const [openOauth2Dialog, setOpenOauth2Dialog] = React.useState(false)
  const ssoSettings = useAuthenticationStore(s => s.ssoSettings)

  return (
    <>
      <DeleteIdentityProviderModal
        isOpen={openDeleteIdentityProvider}
        onClose={() => {
          setOpenDeleteIdentityProvider(false)
        }}
      />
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

      {ssoSettings?.ssoIdpProvider?.protocol === 'saml' && (
        <Button
          variant={'outline'}
          onClick={() => {
            setOpenSamlDialog(true)
          }}
        >
          <Image src={saml} alt="SAML" width={25} height={25} />
          <span className="ml-5">
            {t('editProvider', {
              ns: 'authentication',
              type: 'SAML',
            })}
          </span>
        </Button>
      )}

      {ssoSettings?.ssoIdpProvider?.protocol === 'oidc' && (
        <Button
          variant={'outline'}
          onClick={() => {
            setOpenOidcDialog(true)
          }}
        >
          <Image src={oidc} alt="OIDC" width={25} height={25} />
          <span className="ml-5">
            {t('editProvider', {
              ns: 'authentication',
              type: 'OIDC',
            })}
          </span>
        </Button>
      )}

      {ssoSettings?.ssoIdpProvider?.protocol === 'oauth2' && (
        <Button
          variant={'outline'}
          onClick={() => {
            setOpenOauth2Dialog(true)
          }}
        >
          <Image src={oauth2} alt="OAuth2" width={25} height={25} />
          <span className="ml-5">
            {t('editProvider', {
              ns: 'authentication',
              type: 'OAuth2',
            })}
          </span>
        </Button>
      )}

      <Button
        variant={'ghost'}
        onClick={() => {
          setOpenDeleteIdentityProvider(true)
        }}
        size={'icon'}
        className="ml-1"
      >
        <Trash size={18} color="red" />
      </Button>
    </>
  )
}

export default React.memo(EditIdentityProvider)
