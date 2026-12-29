import Cookies from 'js-cookie'

export const setLocaleOnClient = (locale: string, reloadPage = true) => {
  Cookies.set('locale', locale, { expires: 365 })
  if (reloadPage)
    location.reload()
}

export * from './languages'
