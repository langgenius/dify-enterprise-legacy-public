# Dify Enterprise Frontend

Enterprise-grade Dify management platform frontend application, built with Next.js 16+ and React 19.

## 📋 Table of Contents

- [Tech Stack](#tech-stack)
- [Requirements](#requirements)
- [Quick Start](#quick-start)
- [Project Structure](#project-structure)
- [Development Guidelines](#development-guidelines)
- [Available Scripts](#available-scripts)
- [Build & Deployment](#build--deployment)
- [Internationalization](#internationalization)

## 🚀 Tech Stack

### Core Framework
- **[Next.js 16.5.2](https://nextjs.org/)** - React full-stack framework (App Router)
- **[React 19.2.6](https://react.dev/)** - UI library
- **[TypeScript 5.9.3](https://www.typescriptlang.org/)** - Type safety

### UI & Styling
- **[Tailwind CSS 4.1](https://tailwindcss.com/)** - Utility-first CSS framework
- **[shadcn/ui](https://ui.shadcn.com/)** - Component library based on Radix UI
- **[Radix UI](https://www.radix-ui.com/)** - Unstyled UI primitives
- **[Lucide React](https://lucide.dev/)** - Icon library
- **[next-themes](https://github.com/pacocoursey/next-themes)** - Theme switching

### State Management & Data Fetching
- **[@tanstack/react-query](https://tanstack.com/query/latest)** - Server state management
- **[Zustand](https://zustand-demo.pmnd.rs/)** - Client state management
- **[use-context-selector](https://github.com/dai-shi/use-context-selector)** - Optimized Context

### Forms & Validation
- **[@tanstack/react-form](https://tanstack.com/form/latest)** - Form management (recommended)
- **[Zod](https://zod.dev/)** - Schema validation

### Internationalization
- **[i18next](https://www.i18next.com/)** - i18n framework
- **[react-i18next](https://react.i18next.com/)** - React integration
- Supported languages: Simplified Chinese, English, Japanese

### Other Tools
- **[ahooks](https://ahooks.js.org/)** - React Hooks library
- **[dayjs](https://day.js.org/)** - Date handling (via custom hook)
- **[recharts](https://recharts.org/)** - Charting library
- **[sonner](https://sonner.emilkowal.ski/)** - Toast notifications

## 💻 Requirements

- **Node.js** >= 21.5.0
- **pnpm** (version 10.x recommended)

## 🏁 Quick Start

### 1. Install Dependencies

```bash
pnpm install --frozen-lockfile
```

### 2. Configure Environment Variables

Copy the example environment file and modify as needed:

```bash
cp env.example.txt .env.local
```

### 3. Start Development Server

```bash
pnpm dev
```

The application will start at http://localhost:3002

## 📁 Project Structure

```
dify-enterprise-frontend/
├── app/                      # Next.js App Router pages
│   ├── (auth)/              # Authentication pages
│   ├── (dashboard)/         # Dashboard pages
│   └── globals.css          # Global styles
├── components/              # React components
│   ├── ui/                  # shadcn/ui base components
│   ├── authentication/      # Authentication components
│   ├── base/                # Base components
│   └── ...                  # Other business components
├── services/                # API service layer
│   ├── auth.ts             # Authentication service
│   ├── members.ts          # Member management
│   └── ...                 # Other services
├── server/                  # Server-side code
│   └── api/                # API interface definitions (auto-generated)
├── hooks/                   # Custom React Hooks
│   ├── use-dayjs.ts        # Date handling hook
│   └── use-mobile.ts       # Mobile detection
├── i18n/                    # Internationalization config
│   ├── en-US/              # English translations
│   ├── zh-Hans/            # Simplified Chinese translations
│   └── ja-JP/              # Japanese translations
├── context/                 # React Context
├── config/                  # Configuration files
├── types/                   # TypeScript type definitions
├── lib/                     # Utility functions
└── themes/                  # Theme styles
```

## 📝 Development Guidelines

### Code Style
- Use **ESLint** for linting and formatting (Prettier is NOT used)
- Run `pnpm eslint-fix` to auto-fix code style issues
- Tailwind class names must be sorted (enforced by ESLint)

### Testing
- Store frontend tests in a `__tests__` subdirectory of the corresponding module directory, using `*.test.ts` or `*.test.tsx` filenames
- For example, `components/base/upload.tsx` is tested in `components/base/__tests__/upload.test.tsx`
- Run `pnpm test` to execute all tests

### Component Development
- UI components must be imported from `@/components/ui`
- Keep components small and focused
- Use semantic shadcn colors (e.g., `bg-muted`, `text-primary`)

### Data Fetching
- Use `@tanstack/react-query`'s `useQuery` and `useMutation`
- Import API service functions from `@/services`
- Do NOT use `fetch` or `axios` directly in components

### Form Handling
- Use `@tanstack/react-form` + `zod` for form validation
- Use input from `@/components/base/input.tsx`

### Date Handling
- **Do NOT import dayjs directly**
- Use the custom hook: `import { useDayjs } from '@/hooks/use-dayjs'`

### Internationalization
- All user-facing text must be internationalized
- Use `t('key')` function
- Translation files are located in `/i18n` directory

### Git Commits
- All commit messages MUST be in English
- Follow [Conventional Commits](https://www.conventionalcommits.org/) specification

## 🔧 Available Scripts

```bash
# Development mode (port 3002)
pnpm dev

# Build for production
pnpm build

# Start production server
pnpm start

# Lint code
pnpm lint

# Check types
pnpm typecheck

# Run tests
pnpm test

# Check translations
pnpm i18n:check

# Run all quality checks
pnpm check

# Auto-fix code style
pnpm eslint-fix
```

### Quality Checks

Run the same quality gate used by GitHub Actions:

```bash
pnpm check
```

The command runs lint, type checking, tests, and i18n validation in sequence. It stops at the first failed check and returns a non-zero exit code.

To troubleshoot a failure, rerun the failed check individually:

```bash
pnpm lint
pnpm typecheck
pnpm test
pnpm i18n:check
```

Existing lint warnings do not fail the quality gate, but lint errors do. Run `pnpm build` separately for a full production build check.

## 🏗️ Build & Deployment

### Docker Deployment

```bash
# Build image
docker build -t dify-enterprise-frontend .

# Run container
docker run -p 3000:3000 dify-enterprise-frontend
```

### Standard Build

```bash
# Install dependencies
pnpm install --frozen-lockfile

# Build
pnpm build

# Start
pnpm start
```

## 🌍 Internationalization

The project supports multiple languages:

- 🇨🇳 Simplified Chinese (zh-Hans)
- 🇺🇸 English (en-US)
- 🇯🇵 Japanese (ja-JP)

Translation files are located in the `i18n/` directory, with one subdirectory per language.

## 📚 Additional Documentation

- [AGENTS.md](./AGENTS.md) - AI coding guide and architecture documentation
- [API Documentation](./public/Dify%20Enterprise%20Admin%20APIs.postman_collection.json) - Postman API collection

## 🔗 Related Links

- [Dify Official Website](https://dify.ai/)
- [Next.js Documentation](https://nextjs.org/docs)
- [shadcn/ui Documentation](https://ui.shadcn.com/)
- [Tailwind CSS Documentation](https://tailwindcss.com/docs)
