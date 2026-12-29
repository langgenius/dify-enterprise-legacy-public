import { z } from 'zod'
import { endpointSchemeIsValid, endpointUsesTls } from './scheme'

export function createEndpointFormSchema(t: (key: string, options?: { ns: string }) => string) {
  return z.object({
    endpoint: z.string().refine(
      endpointSchemeIsValid,
      { message: t('parameterConfig.endpointUrlFormat', { ns: 'otel' }) },
    ),
    protocol: z.enum(['HTTP_PROTOBUF', 'HTTP_JSON', 'GRPC']),
    compression: z.string(),
    timeout: z.string().regex(/^\d+[s]$/, { message: t('parameterConfig.timeoutPlaceholder', { ns: 'otel' }) }),
    tlsInsecureSkipVerify: z.boolean(),
    tlsCaPem: z.string(),
    tlsClientKeyPem: z.string(),
    tlsClientCertPem: z.string(),
    headers: z.array(z.object({
      key: z.string(),
      value: z.string(),
    })),
  }).superRefine((data, ctx) => {
    if (endpointUsesTls(data.endpoint) && !data.tlsInsecureSkipVerify && !data.tlsCaPem?.trim()) {
      ctx.addIssue({
        code: 'custom',
        message: t('parameterConfig.tlsCaPemRequired', { ns: 'otel' }),
        path: ['tlsCaPem'],
      })
    }
  })
}
