# KEDA Zero Scaling MCP Server API Documentation

## Overview

The KEDA Zero Scaling MCP Server provides a Model Context Protocol (MCP) interface for managing KEDA operations with graceful termination webhook support. This API enables zero scaling configurations, webhook validation, and comprehensive KEDA management.

## API Structure

### MCP Server Information
- **Name**: `keda-mcp-server` 
- **Version**: `1.0.0`
- **Protocol**: Model Context Protocol (MCP)
- **Transport**: `stdio` (default) or `http`
- **Capabilities**: Tools execution, webhook validation, KEDA management

### Base Configuration

#### MCP Transport Configuration
```yaml
mcp:
  transport: stdio  # or "http"
  port: 3333       # HTTP port when transport is "http"
```

---

## Available Tools

### 1. `keda_install`

Installs KEDA core components and HTTP add-on using Helm.

#### Schema
```json
{
  "name": "keda_install",
  "description": "Install KEDA core and HTTP add-on components",
  "inputSchema": {
    "type": "object",
    "properties": {
      "kubernetesVersion": {
        "type": "string",
        "description": "Target Kubernetes version for compatibility checking",
        "default": "1.29",
        "examples": ["1.28", "1.29", "1.30"]
      },
      "httpAddonEnabled": {
        "type": "boolean", 
        "description": "Enable KEDA HTTP Add-on for zero scaling",
        "default": true
      },
      "namespace": {
        "type": "string",
        "description": "Kubernetes namespace for KEDA installation",
        "default": "keda"
      },
      "upgradeIfExists": {
        "type": "boolean",
        "description": "Upgrade existing installation if found",
        "default": false
      }
    }
  }
}
```

#### Request Example
```json
{
  "method": "tools/call",
  "params": {
    "name": "keda_install",
    "arguments": {
      "kubernetesVersion": "1.29",
      "httpAddonEnabled": true,
      "namespace": "keda",
      "upgradeIfExists": true
    }
  }
}
```

#### Response Schema
```json
{
  "type": "object",
  "properties": {
    "success": {
      "type": "boolean",
      "description": "Installation success status"
    },
    "message": {
      "type": "string", 
      "description": "Human-readable status message"
    },
    "components": {
      "type": "object",
      "properties": {
        "kedaCore": {
          "type": "object",
          "properties": {
            "version": {"type": "string"},
            "status": {"type": "string"},
            "chartVersion": {"type": "string"}
          }
        },
        "httpAddon": {
          "type": "object", 
          "properties": {
            "version": {"type": "string"},
            "status": {"type": "string"},
            "enabled": {"type": "boolean"}
          }
        }
      }
    },
    "installationTime": {
      "type": "string",
      "format": "date-time"
    },
    "warnings": {
      "type": "array",
      "items": {"type": "string"}
    }
  }
}
```

---

### 2. `keda_apply`

Applies zero scaling configuration to a deployment using KEDA ScaledObject.

#### Schema
```json
{
  "name": "keda_apply",
  "description": "Apply zero scaling to a Kubernetes deployment",
  "inputSchema": {
    "type": "object",
    "required": ["namespace", "deployment"],
    "properties": {
      "namespace": {
        "type": "string",
        "description": "Kubernetes namespace containing the deployment"
      },
      "deployment": {
        "type": "string", 
        "description": "Name of the deployment to scale"
      },
      "minReplicas": {
        "type": "integer",
        "description": "Minimum number of replicas",
        "default": 0,
        "minimum": 0
      },
      "maxReplicas": {
        "type": "integer",
        "description": "Maximum number of replicas",
        "default": 10,
        "minimum": 1
      },
      "targetConcurrency": {
        "type": "integer",
        "description": "Target HTTP requests per replica",
        "default": 100,
        "minimum": 1
      },
      "scaledownPeriod": {
        "type": "integer",
        "description": "Scale down period in seconds",
        "default": 180,
        "minimum": 30
      },
      "gracefulTermination": {
        "type": "boolean",
        "description": "Enable graceful termination via webhook",
        "default": true
      }
    }
  }
}
```

#### Request Example
```json
{
  "method": "tools/call",
  "params": {
    "name": "keda_apply", 
    "arguments": {
      "namespace": "production",
      "deployment": "web-api",
      "minReplicas": 0,
      "maxReplicas": 20,
      "targetConcurrency": 50,
      "scaledownPeriod": 60,
      "gracefulTermination": true
    }
  }
}
```

#### Response Schema
```json
{
  "type": "object", 
  "properties": {
    "success": {"type": "boolean"},
    "message": {"type": "string"},
    "scaledObject": {
      "type": "object",
      "properties": {
        "name": {"type": "string"},
        "namespace": {"type": "string"},
        "targetRef": {
          "type": "object",
          "properties": {
            "name": {"type": "string"},
            "kind": {"type": "string"}
          }
        },
        "triggers": {
          "type": "array",
          "items": {
            "type": "object",
            "properties": {
              "type": {"type": "string"},
              "metadata": {"type": "object"}
            }
          }
        },
        "minReplicas": {"type": "integer"},
        "maxReplicas": {"type": "integer"},
        "cooldownPeriod": {"type": "integer"}
      }
    },
    "gracefulTermination": {
      "type": "object",
      "properties": {
        "enabled": {"type": "boolean"},
        "annotation": {"type": "string"},
        "webhookStatus": {"type": "string"}
      }
    },
    "createdAt": {"type": "string", "format": "date-time"}
  }
}
```

---

### 3. `keda_status`

Checks KEDA installation status and component health.

#### Schema
```json
{
  "name": "keda_status",
  "description": "Check KEDA installation status and component health",
  "inputSchema": {
    "type": "object",
    "properties": {
      "namespace": {
        "type": "string",
        "description": "KEDA namespace to check",
        "default": "keda"
      },
      "fullCheck": {
        "type": "boolean",
        "description": "Perform comprehensive health checks",
        "default": false
      },
      "includeMetrics": {
        "type": "boolean", 
        "description": "Include performance metrics",
        "default": false
      }
    }
  }
}
```

#### Request Example
```json
{
  "method": "tools/call",
  "params": {
    "name": "keda_status",
    "arguments": {
      "namespace": "keda",
      "fullCheck": true,
      "includeMetrics": true
    }
  }
}
```

#### Response Schema
```json
{
  "type": "object",
  "properties": {
    "overall": {
      "type": "string",
      "enum": ["Healthy", "Warning", "Critical", "Not Installed"]
    },
    "components": {
      "type": "object", 
      "properties": {
        "operator": {
          "type": "object",
          "properties": {
            "status": {"type": "string"},
            "version": {"type": "string"},
            "replicas": {"type": "integer"},
            "readyReplicas": {"type": "integer"},
            "uptime": {"type": "string"}
          }
        },
        "metricsServer": {
          "type": "object",
          "properties": {
            "status": {"type": "string"},
            "version": {"type": "string"},
            "replicas": {"type": "integer"},
            "readyReplicas": {"type": "integer"}
          }
        },
        "httpAddon": {
          "type": "object",
          "properties": {
            "installed": {"type": "boolean"},
            "operator": {
              "type": "object",
              "properties": {
                "status": {"type": "string"},
                "version": {"type": "string"},
                "replicas": {"type": "integer"}
              }
            },
            "interceptor": {
              "type": "object",
              "properties": {
                "status": {"type": "string"},
                "replicas": {"type": "integer"},
                "readyReplicas": {"type": "integer"}
              }
            }
          }
        }
      }
    },
    "scaledObjects": {
      "type": "object",
      "properties": {
        "total": {"type": "integer"},
        "active": {"type": "integer"},
        "paused": {"type": "integer"},
        "ready": {"type": "integer"}
      }
    },
    "metrics": {
      "type": "object",
      "properties": {
        "cpu": {"type": "object"},
        "memory": {"type": "object"},
        "scalingEvents": {"type": "integer"}
      }
    },
    "webhook": {
      "type": "object",
      "properties": {
        "enabled": {"type": "boolean"},
        "status": {"type": "string"},
        "certificateExpiry": {"type": "string"}
      }
    },
    "checkedAt": {"type": "string", "format": "date-time"}
  }
}
```

---

### 4. `webhook_validate`

Validates webhook configuration, TLS certificates, and connectivity.

#### Schema
```json
{
  "name": "webhook_validate", 
  "description": "Validate webhook configuration and TLS certificates",
  "inputSchema": {
    "type": "object",
    "properties": {
      "fullValidation": {
        "type": "boolean",
        "description": "Perform comprehensive validation including connectivity tests",
        "default": false
      },
      "certificateCheck": {
        "type": "boolean",
        "description": "Check TLS certificate validity and expiration",
        "default": true
      },
      "connectivityTest": {
        "type": "boolean",
        "description": "Test webhook endpoint connectivity",
        "default": false
      }
    }
  }
}
```

#### Request Example
```json
{
  "method": "tools/call",
  "params": {
    "name": "webhook_validate",
    "arguments": {
      "fullValidation": true,
      "certificateCheck": true, 
      "connectivityTest": true
    }
  }
}
```

#### Response Schema
```json
{
  "type": "object",
  "properties": {
    "valid": {"type": "boolean"},
    "status": {"type": "string"},
    "configuration": {
      "type": "object",
      "properties": {
        "enabled": {"type": "boolean"},
        "port": {"type": "integer"},
        "certDir": {"type": "string"},
        "webhookName": {"type": "string"},
        "namespace": {"type": "string"},
        "failurePolicy": {"type": "string"}
      }
    },
    "certificates": {
      "type": "object",
      "properties": {
        "present": {"type": "boolean"},
        "valid": {"type": "boolean"},
        "expiry": {"type": "string", "format": "date-time"},
        "daysUntilExpiry": {"type": "integer"},
        "issuer": {"type": "string"},
        "subjects": {"type": "array", "items": {"type": "string"}}
      }
    },
    "connectivity": {
      "type": "object",
      "properties": {
        "reachable": {"type": "boolean"},
        "responseTime": {"type": "number"},
        "tlsHandshake": {"type": "boolean"},
        "lastError": {"type": "string"}
      }
    },
    "mutatingWebhook": {
      "type": "object", 
      "properties": {
        "configured": {"type": "boolean"},
        "rules": {"type": "array"},
        "clientConfig": {"type": "object"}
      }
    },
    "gracefulTermination": {
      "type": "object",
      "properties": {
        "enabled": {"type": "boolean"},
        "terminationGracePeriodSeconds": {"type": "integer"},
        "preStopDelaySeconds": {"type": "integer"},
        "annotationKey": {"type": "string"}
      }
    },
    "warnings": {
      "type": "array",
      "items": {"type": "string"}
    },
    "errors": {
      "type": "array", 
      "items": {"type": "string"}
    },
    "validatedAt": {"type": "string", "format": "date-time"}
  }
}
```

---

## Webhook API

The webhook server exposes the following HTTP endpoints:

### Mutating Admission Webhook

#### POST `/mutate`

Kubernetes admission webhook endpoint for pod mutation.

**Content-Type**: `application/json`
**Request Body**: `AdmissionReview` object (Kubernetes format)
**Response**: Modified `AdmissionReview` with patch operations

#### GET `/healthz`

Health check endpoint.

**Response**: `200 OK` with "OK" body

#### GET `/metrics` 

Basic metrics endpoint.

**Response**: JSON object with webhook metrics

---

## Error Responses

### Standard Error Format
```json
{
  "success": false,
  "error": {
    "code": "ERROR_CODE",
    "message": "Human-readable error message",
    "details": {}
  },
  "timestamp": "2025-01-07T10:30:00Z"
}
```

### Common Error Codes

| Code | Description |
|------|-------------|
| `KEDA_NOT_FOUND` | KEDA components not installed |
| `DEPLOYMENT_NOT_FOUND` | Target deployment does not exist |
| `WEBHOOK_CONFIG_INVALID` | Webhook configuration validation failed |
| `TLS_CERT_ERROR` | TLS certificate issues |
| `K8S_CONNECTION_ERROR` | Kubernetes API connection failed |
| `INVALID_NAMESPACE` | Specified namespace does not exist |
| `PERMISSION_DENIED` | Insufficient Kubernetes RBAC permissions |

---

## Configuration Schema

### Complete Configuration File Format
```yaml
mcp:
  transport: stdio
  port: 3333

keda:
  namespace: keda
  version:
    autoDetect: true
    core: "2.16.0"
    httpAddon: "0.9.0"
  scaling:
    defaultMinReplicas: 0
    defaultMaxReplicas: 10
    scaledownPeriod: 180
    targetConcurrency: 100
  httpAddon:
    enabled: true
    interceptor:
      minReplicas: 1
      maxReplicas: 50

kubernetes:
  kubeconfig: ""
  context: ""

webhook:
  enabled: true
  port: 8443
  certDir: "/etc/certs"
  tlsCertFile: "tls.crt"
  tlsPrivateKeyFile: "tls.key"
  webhookName: "graceful-termination-webhook"
  webhookNamespace: "keda"
  failurePolicy: "Ignore"
  gracefulTermination:
    terminationGracePeriodSeconds: 60
    preStopDelaySeconds: 30
    annotationKey: "skuber-plus.io/graceful-termination"
```

---

## Authentication & Security

- **Transport Security**: TLS 1.2+ for webhook endpoints
- **Kubernetes Authentication**: Uses service account tokens or kubeconfig
- **RBAC Requirements**: Requires appropriate permissions for KEDA resources
- **Webhook Security**: mTLS with Kubernetes API server
- **Certificate Management**: Supports cert-manager integration

For detailed deployment instructions, see [DEPLOYMENT_GUIDE.md](./DEPLOYMENT_GUIDE.md).