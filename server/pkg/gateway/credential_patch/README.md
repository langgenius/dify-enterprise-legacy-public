# Credential Patcher

## Overview

The `dify_credential_patcher` is a Caddy middleware that enhances Dify's credential management by patching API responses with enterprise features. It intercepts specific endpoints and enriches responses with credential source information and usage permissions.

## Purpose

This extension bridges Dify's core API with enterprise credential management, providing:

- **Credential Source Identification**: Distinguishes between local and enterprise credentials
- **Usage Permission Control**: Enforces credential policies based on enterprise rules
- **Seamless Integration**: Enhances API responses transparently without core service modifications

## Supported API Endpoints

The extension patches responses for these endpoints:

### Tool Provider Credentials

- **Endpoint**: `GET /console/api/workspaces/current/tool-provider/builtin/{provider}/credential/info`
- **Purpose**: Lists tool provider credentials with enterprise enhancements

### Model Provider Credentials  

- **Endpoint**: `GET /console/api/workspaces/current/model-providers`
- **Purpose**: Lists model providers and their credentials with enterprise enhancements

## Response Data Structure

### Tool Credential Response

Original responses are enhanced with additional fields:

```json
{
  "supported_credential_types": ["api_key", "oauth2"],
  "is_oauth_custom_client_enabled": true,
  "credentials": [
    {
      "id": "cred_123",
      "name": "My API Key",
      "provider": "openai",
      "credential_type": "api_key",
      "is_default": false,
      "credentials": {...},
      "from_enterprise": true,        // NEW: Indicates if credential is from enterprise
      "allowed_to_use": true          // NEW: Indicates if plugin can use this credential
    }
  ]
}
```

### Model Provider Response

Model provider responses include enhanced credential information:

```json
{
  "data": [
    {
      "tenant_id": "tenant_123",
      "provider": "openai",
      "label": {...},
      "description": {...},
      "custom_configuration": {
        "status": "active",
        "current_credential_id": "cred_456",
        "current_credential_name": "Enterprise OpenAI Key",
        "available_credentials": [
          {
            "credential_id": "cred_456",
            "credential_name": "Enterprise OpenAI Key",
            "from_enterprise": true,      // NEW: Indicates if credential is from enterprise
            "allowed_to_use": true        // NEW: Indicates if plugin can use this credential
          }
        ],
        "custom_models": [
          {
            "model": "gpt-4",
            "model_type": "chat",
            "credentials": {...},
            "available_model_credentials": [
              {
                "credential_id": "cred_456",
                "credential_name": "Enterprise OpenAI Key",
                "from_enterprise": true,  // NEW: Indicates if credential is from enterprise
                "allowed_to_use": true    // NEW: Indicates if plugin can use this credential
              }
            ]
          }
        ]
      }
    }
  ]
}
```

## Configuration

### Caddyfile Syntax

```caddyfile
dify_credential_patcher "redis://<redis_host>:<redis_port>/<redis_db>"
```

### Parameters

- **Redis Connection String**: Required. Points to the Redis instance for credential management
  - Format: `redis://[username:password@]host:port/database`
  - Example: `redis://:password@localhost:6379/3`

### Example Configuration

```caddyfile
console.dify.local {
    route {
        # Handle tool provider credential requests
        handle /console/api/workspaces/current/tool-provider/builtin/* {
            dify_credential_patcher "redis://:password@redis:6379/3"
            reverse_proxy http://api:5001
        }
        
        # Handle model provider requests
        handle /console/api/workspaces/current/model-providers {
            dify_credential_patcher "redis://:password@redis:6379/3"
            reverse_proxy http://api:5001
        }
        
        # Other routes...
    }
}
```

## How It Works

1. **Request Interception**: Catches requests to supported endpoints
2. **Response Capture**: Captures the original API response
3. **Credential Lookup**: Queries the enterprise credential system via Redis/MQ
4. **Response Enhancement**: Adds enterprise-specific fields
5. **Policy Enforcement**: Applies credential usage policies
6. **Response Delivery**: Returns the enhanced response

## Enterprise Integration

The extension connects to enterprise credential management through:

- **Redis Message Queue**: Handles credential existence checks and policy retrieval
- **Credential Policies**: Enforces usage permissions by provider
- **Enterprise Credential Store**: Identifies enterprise-managed credentials

## Dependencies

- **Redis**: For credential management and policy storage
- **Caddy v2**: As the underlying web server framework
- **Enterprise Services**: For credential policy management

## Monitoring

The extension logs:

- Pattern matching results
- Credential lookup operations
- Policy enforcement decisions
- Error conditions and fallbacks

Log levels are configurable through Caddy's logging system.
