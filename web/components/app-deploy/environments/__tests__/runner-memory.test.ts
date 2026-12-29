import { minMemoryMib } from '../runner-memory'

describe('runner memory sizing', () => {
  test('rounds worker count at half of 125 millicores', () => {
    expect(minMemoryMib(562)).toBe(448)
    expect(minMemoryMib(563)).toBe(464)
  })
})
