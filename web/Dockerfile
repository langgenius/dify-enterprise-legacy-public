# Use specific Node.js version for consistency
FROM dhi.io/node:24.24.0-alpine3.23-sfw-dev AS base

# Install dependencies and set up pnpm
# Update packages to fix CVE-2024-6119 (libcrypto3, libssl3)
RUN apk update && \
    apk upgrade && \
    apk add --no-cache tzdata tini && \
    npm install -g corepack@latest && \
    corepack enable pnpm

# Set pnpm environment
ENV PNPM_HOME="/pnpm"
ENV PATH="$PNPM_HOME:$PATH"

# Create non-root user early
RUN addgroup -g 1001 -S nodejs && \
    adduser -S nodejs -u 1001 -G nodejs


# Dependencies stage - cache dependencies separately
FROM base AS dependencies
WORKDIR /app/web

# Copy package files
COPY --chown=nodejs:nodejs package.json pnpm-lock.yaml ./

# Install dependencies with cache mount for better layer caching
RUN  pnpm install --frozen-lockfile


# Build stage
FROM base AS builder
WORKDIR /app/web

# Copy dependencies from previous stage
COPY --from=dependencies --chown=nodejs:nodejs /app/web/node_modules ./node_modules

# Copy source code
COPY --chown=nodejs:nodejs . .

# Build the application
RUN pnpm build && \
    # Clean up unnecessary files to reduce image size
    rm -rf .git .github .vscode .idea coverage .nyc_output && \
     # Remove dev dependencies after build (skip scripts to avoid prepare hook issues)
     pnpm prune --prod --ignore-scripts



# Production stage - minimal runtime image
FROM dhi.io/node:24.24.0-alpine3.23-sfw-dev AS production

# Install only runtime dependencies
# Update packages to fix CVE-2024-6119 (libcrypto3, libssl3)
RUN apk update && \
    apk upgrade && \
    apk add --no-cache tini tzdata && \
    npm install -g corepack@latest && \
    corepack enable pnpm && \
    # Create non-root user
    addgroup -g 1001 -S nodejs && \
    adduser -S nodejs -u 1001 -G nodejs

# Set environment variables
ENV NODE_ENV=production \
    API_URL=http://localhost:8082 \
    PORT=3000 \
    TZ=UTC \
    PNPM_HOME="/pnpm" \
    PATH="$PNPM_HOME:$PATH"

# Set timezone
RUN ln -s /usr/share/zoneinfo/${TZ} /etc/localtime && \
    echo ${TZ} > /etc/timezone

# Create app directory with correct permissions
RUN mkdir -p /app/web && \
    chown -R nodejs:nodejs /app

WORKDIR /app/web

# Copy built application with correct ownership
COPY --from=builder --chown=nodejs:nodejs /app/web/public ./public
COPY --from=builder --chown=nodejs:nodejs /app/web/.next/standalone ./
COPY --from=builder --chown=nodejs:nodejs /app/web/.next/static ./.next/static

# Copy configuration files
COPY --chown=nodejs:nodejs docker/entrypoint.sh ./entrypoint.sh

# Make entrypoint executable
RUN chmod +x ./entrypoint.sh

# Build arguments
ARG COMMIT_SHA
ENV COMMIT_SHA=${COMMIT_SHA}

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=40s --retries=3 \
    CMD node -e "require('http').get('http://localhost:3000/health', (r) => {if (r.statusCode !== 200) process.exit(1)})" || exit 1

# Switch to non-root user
USER nodejs

# Expose port (documentation only, doesn't publish)
EXPOSE 3000

# Use tini as PID 1 to handle signals properly
ENTRYPOINT ["/sbin/tini", "--", "/bin/sh", "./entrypoint.sh"]
