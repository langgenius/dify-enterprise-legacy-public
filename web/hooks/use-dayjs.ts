import { useGetLanguage } from '@/context/i18n'
import { useEffect } from 'react'
import dayjs from 'dayjs'
import zh from 'dayjs/locale/zh-cn'
import jp from 'dayjs/locale/ja'

import relativeTime from 'dayjs/plugin/relativeTime'
dayjs.extend(relativeTime)

const useDayjs = () => {
  const lang = useGetLanguage()
  useEffect(() => {
    if (lang === 'zh_CN' || lang === 'zh_Hans')
      dayjs.locale(zh)
    else if (lang === 'ja_JP')
      dayjs.locale(jp)
    else
      dayjs.locale('en')
  }, [lang])
  return dayjs
}

export default dayjs
export { useDayjs }
