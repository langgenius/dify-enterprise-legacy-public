import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { NumberPicker } from '../number-picker'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => ({
      'numberPicker.decreaseValue': 'Decrease value',
      'numberPicker.increaseValue': 'Increase value',
    }[key] ?? key),
  }),
}))

describe('NumberPicker', () => {
  it('supports keyboard activation for increasing and decreasing', async () => {
    const onChange = jest.fn()
    const onIncrease = jest.fn()
    const onDecrease = jest.fn()
    const user = userEvent.setup()

    render(<NumberPicker value={1} min={0} max={2} onChange={onChange} onIncrease={onIncrease} onDecrease={onDecrease} />)

    const increaseButton = screen.getByRole('button', { name: 'Increase value' })
    const decreaseButton = screen.getByRole('button', { name: 'Decrease value' })

    increaseButton.focus()
    await user.keyboard('{Enter}')
    decreaseButton.focus()
    await user.keyboard(' ')

    expect(onIncrease).toHaveBeenCalledTimes(1)
    expect(onDecrease).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenNthCalledWith(1, 2)
    expect(onChange).toHaveBeenNthCalledWith(2, 1)
  })

  it('disables controls at the configured bounds', () => {
    render(<NumberPicker value={1} min={1} max={1} />)

    expect(screen.getByRole('button', { name: 'Increase value' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Decrease value' })).toBeDisabled()
  })

  it('disables both controls when disabled', () => {
    render(<NumberPicker value={1} disabled />)

    expect(screen.getByRole('button', { name: 'Increase value' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Decrease value' })).toBeDisabled()
  })
})
