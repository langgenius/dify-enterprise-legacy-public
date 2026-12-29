import { defineConfig } from 'knip/config'

export default defineConfig(() => ({
  project: [
    '**/!(*.test|*.spec).{ts,tsx}!',
    '**/*.css!',
    '**/*.{test,spec}.{ts,tsx}',
    'scripts/**/*.js',
    '*.{js,mjs,ts}',
    '!server/**',
    '!.next/**',
    '!public/**',
    '!**/{fixtures,__fixtures__}/**',
  ],
  next: true,
}))
