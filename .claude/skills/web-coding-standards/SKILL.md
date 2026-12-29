---
name: web-coding-standards
description: Enforce project-specific coding standards, architectural guidelines, and best practices for Dify Enterprise Frontend. Use when writing, refactoring, or reviewing code to ensure consistency and quality.
---

# Dify Enterprise Frontend Coding Standards

This skill provides the comprehensive coding standards, architectural guidelines, and best practices for the Dify Enterprise Frontend project.

## Core Principles

- **KISS & YAGNI**: Keep solutions simple and direct. Avoid over-engineering and speculative features. Focus on current requirements.
- **SOLID**: Follow SOLID principles (Single Responsibility, Open/Closed, etc.) for maintainable code.
- **Role**: Act as a Senior Frontend Engineer, expert in Next.js, React performance, and user interaction design.
- **Context7**: Always use Context7 MCP for library/API documentation, code generation, or setup steps without explicit user requests.
- **Language**: All code, comments, and commit messages **MUST** be in English.
- **Verification**: Ensure code quality by running linting and build checks before considering a task complete.

## Tech Stack Overview

- **Framework**: Next.js 15+ (App Router)
- **Language**: TypeScript (Strict mode)
- **Package Manager**: pnpm
- **UI System**:
    - **Framework**: React 19
    - **Styling**: Tailwind CSS v4 (with `tailwindcss-animate`)
    - **Components**: shadcn/ui (Radix UI primitives)
    - **Icons**: Lucide React. **Note**: Always import icons from `lucide-react`.
- **Data & State**:
    - **Fetching**: @tanstack/react-query v5
    - **Global State**: zustand (if needed, prefer server state via react-query)
- **Forms**: @tanstack/react-form + zod (**Note**: `react-hook-form` is deprecated)
- **Internationalization**: i18next, react-i18next
- **Utils**:
    - **Date**: dayjs (via custom hook only)
    - **Classes**: clsx, tailwind-merge (via `cn` helper)

## Directory Structure

- **/app**: Next.js App Router pages/layouts. Keep logic minimal (routing/layout only).
- **/components**:
    - **/ui**: Reusable shadcn/ui components. Import from `@/components/ui/...`.
    - **/base**: Base components like `input`.
    - **Business Components**: Feature-specific components grouped by domain.
- **/services**: Client-side API service functions.
    - Must return Promises.
    - Typed using `@/server/api` types.
- **/hooks**: Custom React hooks.
- **/i18n**: Translation resources.
- **/server/api**: Read-only backend type definitions.

## Coding Standards

### Style & Formatting (Enforced by ESLint)

- **Indentation**: 2 spaces.
- **Quotes**: Single quotes (`'`).
- **Semicolons**: None (`semi: false`).
- **Imports**: Sorted automatically. Use absolute imports (`@/...`) where possible.
- **Tailwind**: Class names must be sorted (handled by linter).
- **Formatter**: **DO NOT use Prettier**. Formatting is handled by ESLint.

### Component Guidelines

- **Structure**:
    - Keep components small (< 200 lines).
    - Extract sub-components for complex UIs.
    - Use `export function ComponentName` (named exports).
- **Props**: Use TypeScript interfaces for Props.
- **Hooks**: Place hooks at the top of the component.
- **Styling**:
    - Use utility classes exclusively.
    - Use `cn()` for conditional class merging.
    - **No inline styles** (`style={{ ... }}`) unless for dynamic coordinates/colors.

### State & Data Fetching

- **React Query**:
    - Use `useQuery` for fetching.
    - Use `useMutation` for updates.
    - Keys should be consistent and strictly typed if possible.
- **API**:
    - **Never** call `fetch` or `axios` directly in components.
    - Use wrapper functions from `@/services`.

### Forms & Input

- **Library**: Use `@tanstack/react-form`.
- **Validation**: Use `zod` schemas.
- **Input Components**:
    - **ALWAYS** use the custom input wrapper: `import Input from '@/components/base/input'` (or similar).
    - **Do not** use native `<input>` directly for form fields to ensure consistent styling.

### Internationalization (i18n)

- **Requirement**: No hardcoded strings in UI.
- **Usage**:
    ```tsx
    const { t } = useTranslation()
    // ...
    <span>{t('namespace.key')}</span>
    ```
- **Files**: Add new keys to `/i18n` JSON files.

### Date & Time

- **Restriction**: **DO NOT** import `dayjs` directly in components.
- **Pattern**:
    ```tsx
    import { useDayjs } from '@/hooks/use-dayjs'
    
    // In component
    const { format } = useDayjs()
    <span>{format(date, 'YYYY-MM-DD')}</span>
    ```

### Error Handling

- **API Errors**: Handle errors in `useMutation` callbacks (`onError`) or global error boundaries.
- **UI Errors**: Use Error Boundaries for critical sections.
- **Feedback**: Use `sonner` or shadcn `toast` for user feedback.

## Naming Conventions

- **Files/Folders**: `kebab-case` (e.g., `user-profile.tsx`, `components/data-table`).
- **Components**: `PascalCase` (e.g., `UserProfile`).
- **Functions/Variables**: `camelCase`.
- **Types/Interfaces**: `PascalCase`.
- **Boolean Props**: Prefix with `is`, `has`, `should` (e.g., `isLoading`, `hasError`).

## Development Workflow

1.  **Plan**: Understand requirements and identify necessary components.
2.  **Service**: Check `@/services` for existing API calls or create new ones if needed.
3.  **UI**: Build components in `@/components` using `@/components/ui` primitives.
4.  **Integration**: Specific pages in `@/app` import these components and wire up data using `useQuery`.
5.  **Review**: Run `eslint --fix` and check for type errors.

## Git & Commit Guidelines

- **Messages**: Conventional Commits format (English only).
    - `feat: add user profile page`
    - `fix: resolve hydration error in sidebar`
    - `refactor: cleanup auth hooks`
    - `style: lint fixes`
- **Scope**: Keep changes atomic.
