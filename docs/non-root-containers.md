# Non-Root Container Configuration

## Overview

All Dify Enterprise services have been configured to run as non-root users for enhanced security. This follows container security best practices and the principle of least privilege.

## Security Benefits

1. **Reduced Attack Surface**: Running as non-root limits the potential damage from container escape vulnerabilities
2. **Compliance**: Meets security standards and compliance requirements (CIS benchmarks, PCI-DSS, etc.)
3. **Defense in Depth**: Adds an additional security layer if the application is compromised
4. **Kubernetes Compatibility**: Works seamlessly with Kubernetes Pod Security Policies and Security Contexts

## Implementation Details

### User Configuration

All services run as user `appuser` with:
- **UID**: 1001
- **GID**: 1001
- **Home Directory**: `/app`
- **Shell**: `/bin/false` (no shell access)

### Modified Services

The following services have been updated to run as non-root:

1. **enterprise** - Main enterprise service (port 8082)
2. **gateway** - API gateway service
3. **audit** - Audit logging service (port 8083)
4. **plugin-connector** - Plugin connectivity service (port 8000)
5. **plugin-crd** - Kubernetes CRD controller
6. **plugin-shader** - Plugin processing service (port 8000)

### Key Changes

#### Dockerfile Updates

Each Dockerfile now includes:

```dockerfile
# Create non-root user and group
RUN groupadd -r appuser --gid=1001 && \
    useradd -r -g appuser --uid=1001 --home-dir=/app --shell=/bin/false appuser

# Copy files with proper ownership
COPY --from=builder --chown=appuser:appuser /src/bin /app/

# Switch to non-root user
USER appuser
```

#### Startup Behavior

Enterprise starts directly with its mounted config because license verification uses
architecture-independent WASM:

```dockerfile
CMD ["/app/enterprise", "-conf", "/app/config.yaml"]
```

Services that still need runtime config rewriting, such as audit, keep a small
start script that writes modified config to `/tmp` instead of editing files in
place as a non-root user.

## Volume Permissions

### Docker Compose

When using Docker Compose with volumes, ensure the host directories have the correct permissions:

```bash
# Create directory with correct ownership
mkdir -p /path/to/volume
chown 1001:1001 /path/to/volume
```

### Kubernetes

Use securityContext in Pod specifications:

```yaml
apiVersion: v1
kind: Pod
spec:
  securityContext:
    runAsUser: 1001
    runAsGroup: 1001
    fsGroup: 1001
  containers:
  - name: enterprise
    image: langgenius/dify-enterprise:latest
    securityContext:
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      runAsNonRoot: true
```

## Testing

### Verify Non-Root Execution

To verify a service is running as non-root:

```bash
# Check running user in container
docker exec <container-id> whoami
# Expected output: appuser

# Check user ID
docker exec <container-id> id
# Expected output: uid=1001(appuser) gid=1001(appuser) groups=1001(appuser)
```

### Test Script

Use the provided test script:

```bash
./test-non-root.sh
```

This script will:
1. Build each service image
2. Verify it runs as non-root user
3. Report the results

## Migration Guide

### For Existing Deployments

1. **Update Images**: Pull the latest images with non-root configuration
2. **Fix Volume Permissions**: Update ownership of mounted volumes:
   ```bash
   chown -R 1001:1001 /path/to/mounted/volumes
   ```
3. **Update Kubernetes Manifests**: Add securityContext if using Kubernetes
4. **Test**: Verify services start correctly and can access required resources

### Common Issues and Solutions

#### Issue: Permission Denied on Volume Mounts

**Solution**: Ensure mounted volumes are owned by UID 1001:
```bash
docker run -v /host/path:/container/path:Z --user 1001:1001 image:tag
```

#### Issue: Cannot Write to Config Files

**Solution**: The start scripts now handle this by copying configs to `/tmp` when modifications are needed.

#### Issue: Library Loading Errors

**Solution**: System libraries in `/usr/lib` remain readable by all users. Application-specific libraries should be placed in `/app` with proper ownership.

## Security Considerations

### What Still Requires Attention

1. **Secrets Management**: Ensure secrets are mounted with appropriate permissions
2. **Network Policies**: Implement network segmentation between services
3. **Resource Limits**: Set CPU/memory limits to prevent resource exhaustion
4. **Security Scanning**: Regularly scan images for vulnerabilities

### Best Practices

1. Use read-only root filesystem where possible
2. Drop all unnecessary Linux capabilities
3. Implement health checks that don't require elevated privileges
4. Use secrets management systems instead of environment variables for sensitive data

## Rollback Plan

If issues arise, you can temporarily revert to root user by:

1. Comment out the `USER appuser` line in Dockerfiles
2. Rebuild images
3. Deploy with warning that this is temporary

**Note**: Running as root should only be a temporary measure while addressing specific issues.

## Compliance

This non-root configuration helps meet requirements for:

- CIS Docker Benchmark 4.1: "Ensure a user for the container has been created"
- NIST 800-190: Application Container Security Guide
- PCI-DSS requirement 2.2.4: "Configure system security parameters to prevent misuse"
- SOC 2 Type II security controls

## Support

For issues related to non-root configuration:

1. Check container logs for permission errors
2. Verify volume ownership (UID 1001)
3. Ensure ports > 1024 are used (all services already comply)
4. Review this documentation for common issues

## Future Improvements

Planned enhancements:

1. **Distroless Images**: Migrate to distroless base images for smaller attack surface
2. **Rootless Containers**: Implement full rootless container runtime
3. **Admission Controllers**: Add OPA policies to enforce non-root at cluster level
4. **Automated Testing**: Add CI/CD checks to prevent root user regression
