import { fireEvent, render, screen } from '@testing-library/react'
import { ResourceStepper } from '../resource-stepper'

function renderStepper(onChange = jest.fn()) {
  render(
    <ResourceStepper
      value="1"
      unit="vCPU"
      minimum={0.1}
      maximum={2}
      step={0.1}
      precision={3}
      onChange={onChange}
      format={String}
      decreaseLabel="Decrease CPU"
      increaseLabel="Increase CPU"
    />,
  )
  return {
    input: screen.getByRole('textbox'),
    onChange,
  }
}

describe('ResourceStepper', () => {
  it('rejects values above the available maximum', () => {
    const { input, onChange } = renderStepper()

    fireEvent.change(input, { target: { value: '2.1' } })

    expect(input).toHaveValue('1')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('restores the previous value when an unfinished value is below the minimum', () => {
    const { input, onChange } = renderStepper()

    fireEvent.change(input, { target: { value: '0' } })
    expect(input).toHaveValue('0')
    expect(onChange).not.toHaveBeenCalled()

    fireEvent.blur(input)
    expect(input).toHaveValue('1')
  })

  it('accepts a value within the configured range', () => {
    const { input, onChange } = renderStepper()

    fireEvent.change(input, { target: { value: '0.5' } })

    expect(input).toHaveValue('0.5')
    expect(onChange).toHaveBeenCalledWith('0.5')
  })
})
