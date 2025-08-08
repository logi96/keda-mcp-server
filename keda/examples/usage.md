# KEDA MCP Server Usage Examples

## Basic Usage Workflow

### 1. Start the Server
```bash
# Build and run
go build -o keda-mcp-server ./cmd/server
./keda-mcp-server
```

### 2. Install KEDA
First, install KEDA components on your cluster:

```bash
# Using curl to send MCP request
echo '{"method":"tools/call","params":{"name":"keda_install","arguments":{"kubernetesVersion":"1.29","httpAddonEnabled":true}}}' | ./keda-mcp-server
```

Expected response:
```json
{
  "success": true,
  "result": {
    "success": true,
    "message": "KEDA installation completed successfully",
    "coreVersion": "2.16.0",
    "httpVersion": "0.9.0"
  }
}
```

### 3. Check Installation Status
```bash
echo '{"method":"tools/call","params":{"name":"keda_status","arguments":{}}}' | ./keda-mcp-server
```

Expected response:
```json
{
  "success": true,
  "result": {
    "coreHealthy": true,
    "httpAddonHealthy": true,
    "issues": [],
    "componentStatus": {
      "keda-operator": true,
      "keda-operator-metrics-apiserver": true,
      "keda-admission-webhooks": true,
      "keda-add-ons-http-controller-manager": true,
      "keda-add-ons-http-external-scaler": true,
      "keda-add-ons-http-interceptor": true
    }
  }
}
```

### 4. Apply Zero Scaling to a Deployment
```bash
echo '{"method":"tools/call","params":{"name":"keda_apply","arguments":{"namespace":"default","deployment":"my-web-app"}}}' | ./keda-mcp-server
```

Expected response:
```json
{
  "success": true,
  "result": {
    "success": true,
    "message": "Zero scaling applied successfully",
    "httpScaledObjectCreated": true,
    "serviceUpdated": true,
    "namespace": "default",
    "deployment": "my-web-app"
  }
}
```

## Integration with Claude Desktop

Add to your Claude Desktop MCP configuration:

```json
{
  "mcpServers": {
    "keda": {
      "command": "/path/to/keda-mcp-server",
      "env": {
        "KEDA_NAMESPACE": "keda"
      }
    }
  }
}
```

## Common Use Cases

### Case 1: Development Environment Setup
1. Install KEDA on development cluster
2. Apply zero scaling to reduce resource usage when not developing
3. Monitor status to ensure everything is working

### Case 2: Cost Optimization
1. Identify deployments that can scale to zero
2. Apply zero scaling to non-critical services
3. Monitor resource usage improvements

### Case 3: Production Gradual Rollout
1. Check KEDA status before applying changes
2. Apply zero scaling to staging services first
3. Monitor and validate before production rollout

## Environment Variables

```bash
# Custom namespace
KEDA_NAMESPACE=custom-keda ./keda-mcp-server

# Custom kubeconfig
KUBECONFIG=/path/to/custom/config ./keda-mcp-server

# Custom configuration file
KEDA_MCP_CONFIG=production-config.yaml ./keda-mcp-server
```

## Troubleshooting

### Server Won't Start
- Check KUBECONFIG is set correctly
- Ensure kubectl can connect to cluster
- Verify Helm is installed and accessible

### Installation Fails
- Check cluster permissions (admin access required)
- Ensure Helm repositories are accessible
- Verify namespace doesn't already exist with conflicts

### Zero Scaling Fails
- Ensure deployment exists and has a matching service
- Check that deployment is not already managed by HPA
- Verify KEDA is installed and healthy

### Check Logs
Server logs are written to stderr:
```bash
./keda-mcp-server 2>server.log
```