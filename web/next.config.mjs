import { codeInspectorPlugin } from 'code-inspector-plugin'
import path from 'node:path'

const __dirname = path.resolve()
/** @type {import('next').NextConfig} */
const nextConfig = {
  allowedDevOrigins: ['enterprise.dify.local'],
  turbopack: {
    root: path.resolve(__dirname),
    rules: codeInspectorPlugin({
      bundler: 'turbopack',
      exclude: ['components/ui/popover.tsx'],
    }),
  },
  async redirects() {
    return [
      {
        source: '/dashboard',
        destination: '/dashboard/workspaces',
        permanent: false,
      },
      {
        source: '/dashboard/contacts',
        destination: '/dashboard/members',
        permanent: false,
      },
    ]
  },
  compiler: {
    removeConsole: process.env.NODE_ENV === 'production'
      ? { exclude: ['warn', 'error'] }
      : false,
  },
  output: 'standalone',
}

export default nextConfig
