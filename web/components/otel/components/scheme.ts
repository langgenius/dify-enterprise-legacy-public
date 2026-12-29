const TLS_SCHEMES = new Set(['https:', 'grpcs:'])
const PLAINTEXT_SCHEMES = new Set(['http:', 'grpc:'])

export function endpointUsesTls(endpoint: string): boolean {
  try {
    const u = new URL(endpoint.trim())
    return TLS_SCHEMES.has(u.protocol)
  }
  catch {
    return false
  }
}

export function endpointSchemeIsValid(endpoint: string): boolean {
  try {
    const u = new URL(endpoint.trim())
    return TLS_SCHEMES.has(u.protocol) || PLAINTEXT_SCHEMES.has(u.protocol)
  }
  catch {
    return false
  }
}
