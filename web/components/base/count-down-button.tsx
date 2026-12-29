'use client'
import { useCountDown } from 'ahooks'

type CountDownButtonProps = {
  enabled?: boolean
  leftTime?: number // in milliseconds
  onEnd?: () => void
}

export default function CountDownButton(props: CountDownButtonProps) {
  const [leftTime] = useCountDown({
    leftTime: props.enabled ? props.leftTime : undefined,
    onEnd: () => {
      props.onEnd?.()
    },
  })
  return <span>{Math.round(leftTime / 1000)}</span>
}
