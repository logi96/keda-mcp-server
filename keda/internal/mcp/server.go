// internal/mcp/server.go - Enhanced MCP server with CA integration
// Phase 1: KEDA 3개 + 테스트 5개 + CA 3개 = 총 11개 도구

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/wondermove/keda-mcp-server/internal/autoscaler"
	"github.com/wondermove/keda-mcp-server/internal/keda"
	"github.com/wondermove/keda-mcp-server/internal/webhook"
)

// MCPServer represents a simple MCP server with CA integration and webhook support
type MCPServer struct {
	kedaManager      *keda.Manager
	webhookValidator *webhook.WebhookValidator
	tools            map[string]Tool
}

// Tool represents an MCP tool
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Handler     func(ctx context.Context, params json.RawMessage) (interface{}, error)
}

// MCPRequest represents an MCP request
type MCPRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// MCPResponse represents an MCP response
type MCPResponse struct {
	Success bool        `json:"success"`
	Result  interface{} `json:"result,omitempty"`
	Error   string      `json:"error,omitempty"`
}

// ToolRequest represents a tool execution request
type ToolRequest struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// KEDA request types
type InstallRequest struct {
	KubernetesVersion string `json:"kubernetesVersion,omitempty"`
	HTTPAddonEnabled  bool   `json:"httpAddonEnabled,omitempty"`
}

type ApplyRequest struct {
	Namespace  string `json:"namespace"`
	Deployment string `json:"deployment"`
}

// Test request types
type TestDeploymentRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas,omitempty"`
}

type TestServiceRequest struct {
	Namespace      string `json:"namespace"`
	Name           string `json:"name"`
	DeploymentName string `json:"deploymentName"`
}

type TestResourceCheckRequest struct {
	Namespace      string `json:"namespace"`
	DeploymentName string `json:"deploymentName"`
	ServiceName    string `json:"serviceName"`
}

type TestTrafficRequest struct {
	Namespace    string `json:"namespace"`
	ServiceName  string `json:"serviceName"`
	RequestCount int    `json:"requestCount,omitempty"`
}

type TestCleanupRequest struct {
	Namespace string `json:"namespace"`
}

// CA request types - Phase 1
type CAInstallRequest struct {
	CloudProvider string `json:"cloudProvider"`        // "aws", "azure", "gcp", "generic"
	Version       string `json:"version,omitempty"`    // CA version, default: latest
	NodeGroups    string `json:"nodeGroups,omitempty"` // Node group discovery tags
}

type CAScaleRequest struct {
	NodeGroup   string `json:"nodeGroup"`
	MinSize     int32  `json:"minSize,omitempty"`
	MaxSize     int32  `json:"maxSize,omitempty"`
	DesiredSize int32  `json:"desiredSize,omitempty"`
}

// NewMCPServer creates a new MCP server with CA integration and webhook support
func NewMCPServer(kedaManager *keda.Manager) *MCPServer {
	server := &MCPServer{
		kedaManager: kedaManager,
		tools:       make(map[string]Tool),
	}

	// Register all tools (KEDA + Test + CA + Webhook)
	server.registerTools()

	return server
}

// NewMCPServerWithWebhook creates a new MCP server with webhook validator
func NewMCPServerWithWebhook(kedaManager *keda.Manager, webhookValidator *webhook.WebhookValidator) *MCPServer {
	server := &MCPServer{
		kedaManager:      kedaManager,
		webhookValidator: webhookValidator,
		tools:            make(map[string]Tool),
	}

	// Register all tools (KEDA + Test + CA + Webhook)
	server.registerTools()

	return server
}

// registerTools registers all available tools
func (s *MCPServer) registerTools() {
	// === KEDA Tools (3개) ===

	// Tool 1: KEDA Installation
	s.tools["keda_install"] = Tool{
		Name:        "keda_install",
		Description: "Install KEDA core and HTTP Add-on components",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"kubernetesVersion": {
					"type": "string",
					"description": "Kubernetes version for compatibility (optional)"
				},
				"httpAddonEnabled": {
					"type": "boolean", 
					"description": "Enable HTTP add-on installation",
					"default": true
				}
			}
		}`),
		Handler: s.handleInstall,
	}

	// Tool 2: Zero Scaling Application
	s.tools["keda_apply"] = Tool{
		Name:        "keda_apply",
		Description: "Apply zero scaling to a deployment (scales to 0 when no traffic)",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"deployment": {
					"type": "string", 
					"description": "Deployment name to apply zero scaling"
				}
			},
			"required": ["namespace", "deployment"]
		}`),
		Handler: s.handleApply,
	}

	// Tool 3: Status Check
	s.tools["keda_status"] = Tool{
		Name:        "keda_status",
		Description: "Check KEDA installation status and component health",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {}
		}`),
		Handler: s.handleStatus,
	}

	// Tool 4: Remove Zero Scaling (CRITICAL FIX)
	s.tools["keda_remove"] = Tool{
		Name:        "keda_remove",
		Description: "Remove zero scaling from deployment and restore original service routing",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"deployment": {
					"type": "string",
					"description": "Deployment name to remove zero scaling from"
				}
			},
			"required": ["namespace", "deployment"]
		}`),
		Handler: s.handleRemoveZeroScaling,
	}

	// === Test Tools (5개) ===

	s.tools["test_create_deployment"] = Tool{
		Name:        "test_create_deployment",
		Description: "Create a test nginx deployment for KEDA testing",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"name": {
					"type": "string",
					"description": "Deployment name"
				},
				"replicas": {
					"type": "integer",
					"description": "Number of replicas (default: 1)",
					"default": 1
				}
			},
			"required": ["namespace", "name"]
		}`),
		Handler: s.handleTestCreateDeployment,
	}

	s.tools["test_create_service"] = Tool{
		Name:        "test_create_service",
		Description: "Create a test service for deployment",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"name": {
					"type": "string",
					"description": "Service name"
				},
				"deploymentName": {
					"type": "string",
					"description": "Target deployment name"
				}
			},
			"required": ["namespace", "name", "deploymentName"]
		}`),
		Handler: s.handleTestCreateService,
	}

	s.tools["test_check_resources"] = Tool{
		Name:        "test_check_resources",
		Description: "Check status of test deployment, service and pods",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"deploymentName": {
					"type": "string",
					"description": "Deployment name to check"
				},
				"serviceName": {
					"type": "string",
					"description": "Service name to check"
				}
			},
			"required": ["namespace", "deploymentName", "serviceName"]
		}`),
		Handler: s.handleTestCheckResources,
	}

	s.tools["test_simulate_traffic"] = Tool{
		Name:        "test_simulate_traffic",
		Description: "Simulate HTTP traffic to test service",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace"
				},
				"serviceName": {
					"type": "string",
					"description": "Service name to send traffic to"
				},
				"requestCount": {
					"type": "integer",
					"description": "Number of requests to send (default: 10)",
					"default": 10
				}
			},
			"required": ["namespace", "serviceName"]
		}`),
		Handler: s.handleTestSimulateTraffic,
	}

	s.tools["test_cleanup"] = Tool{
		Name:        "test_cleanup",
		Description: "Clean up all test resources (deployments, services, pods)",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace to cleanup"
				}
			},
			"required": ["namespace"]
		}`),
		Handler: s.handleTestCleanup,
	}

	// === CA Tools (3개) - Phase 1 ===

	// Tool 9: CA Installation
	s.tools["ca_install"] = Tool{
		Name:        "ca_install",
		Description: "Install Cluster Autoscaler for automatic node scaling",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"cloudProvider": {
					"type": "string",
					"description": "Cloud provider (aws, azure, gcp, generic)",
					"enum": ["aws", "azure", "gcp", "generic"]
				},
				"version": {
					"type": "string",
					"description": "CA version (default: v1.21.0)",
					"default": "v1.21.0"
				},
				"nodeGroups": {
					"type": "string",
					"description": "Node group discovery tags (optional)"
				}
			},
			"required": ["cloudProvider"]
		}`),
		Handler: s.handleCAInstall,
	}

	// Tool 10: CA Status Check
	s.tools["ca_status"] = Tool{
		Name:        "ca_status",
		Description: "Check Cluster Autoscaler status and node group information",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {}
		}`),
		Handler: s.handleCAStatus,
	}

	// Tool 11: CA Node Group Scaling
	s.tools["ca_scale_nodegroup"] = Tool{
		Name:        "ca_scale_nodegroup",
		Description: "Scale node group (adjust min/max/desired capacity)",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"nodeGroup": {
					"type": "string",
					"description": "Node group name to scale"
				},
				"minSize": {
					"type": "integer",
					"description": "Minimum node count (optional)"
				},
				"maxSize": {
					"type": "integer",
					"description": "Maximum node count (optional)"
				},
				"desiredSize": {
					"type": "integer",
					"description": "Desired node count (optional)"
				}
			},
			"required": ["nodeGroup"]
		}`),
		Handler: s.handleCAScaleNodeGroup,
	}

	// === Webhook Tools (3개) ===

	// Tool 12: Webhook Certificate Generation
	s.tools["webhook_cert_generate"] = Tool{
		Name:        "webhook_cert_generate",
		Description: "Generate TLS certificates for Container Intelligence Webhook",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace (default: keda-system)",
					"default": "keda-system"
				},
				"serviceName": {
					"type": "string",
					"description": "Webhook service name (default: keda-webhook-server)",
					"default": "keda-webhook-server"  
				},
				"certDir": {
					"type": "string",
					"description": "Certificate directory path (default: ./certs)",
					"default": "./certs"
				}
			}
		}`),
		Handler: s.handleWebhookCertGenerate,
	}

	// Tool 13: Webhook Deployment
	s.tools["webhook_deploy"] = Tool{
		Name:        "webhook_deploy",
		Description: "Deploy Container Intelligence Webhook server with MutatingAdmissionWebhook registration",
		Parameters: json.RawMessage(`{
			"type": "object", 
			"properties": {
				"namespace": {
					"type": "string",
					"description": "Kubernetes namespace (default: keda-system)",
					"default": "keda-system"
				},
				"serviceName": {
					"type": "string",
					"description": "Webhook service name (default: keda-webhook-server)",
					"default": "keda-webhook-server"
				},
				"image": {
					"type": "string", 
					"description": "Container image (default: keda-mcp-server:latest)",
					"default": "keda-mcp-server:latest"
				},
				"port": {
					"type": "integer",
					"description": "Webhook server port (default: 9443)",
					"default": 9443
				},
				"autoGenCerts": {
					"type": "boolean",
					"description": "Auto-generate TLS certificates (default: true)",
					"default": true
				}
			}
		}`),
		Handler: s.handleWebhookDeploy,
	}

	// Tool 14: Webhook Validation
	if s.webhookValidator != nil {
		s.tools["webhook_validate"] = Tool{
			Name:        "webhook_validate",
			Description: "Validate webhook configuration, TLS certificates, and endpoint connectivity",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"fullValidation": {
						"type": "boolean",
						"description": "Perform comprehensive validation including endpoint testing (default: false)",
						"default": false
					}
				}
			}`),
			Handler: s.handleWebhookValidate,
		}
	}
}

// === KEDA Tool Handlers ===

func (s *MCPServer) handleInstall(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req InstallRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, fmt.Errorf("failed to parse install parameters: %w", err)
		}
	}

	log.Printf("Installing KEDA with parameters: %+v", req)

	result, err := s.kedaManager.Install(ctx, req.KubernetesVersion)
	if err != nil {
		return nil, fmt.Errorf("KEDA installation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleApply(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req ApplyRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse apply parameters: %w", err)
	}

	if req.Namespace == "" || req.Deployment == "" {
		return nil, fmt.Errorf("namespace and deployment are required")
	}

	log.Printf("Applying zero scaling to %s/%s", req.Namespace, req.Deployment)

	result, err := s.kedaManager.ApplyZeroScaling(ctx, req.Namespace, req.Deployment)
	if err != nil {
		return nil, fmt.Errorf("zero scaling application failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleStatus(ctx context.Context, params json.RawMessage) (interface{}, error) {
	log.Printf("Checking KEDA status")

	result, err := s.kedaManager.CheckStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("status check failed: %w", err)
	}

	return result, nil
}

// handleRemoveZeroScaling handles zero scaling removal (CRITICAL FIX)
func (s *MCPServer) handleRemoveZeroScaling(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req ApplyRequest // Using same request struct as apply since parameters are identical
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse remove zero scaling parameters: %w", err)
	}

	if req.Namespace == "" || req.Deployment == "" {
		return nil, fmt.Errorf("namespace and deployment are required")
	}

	log.Printf("🗑️ Removing zero scaling from %s/%s", req.Namespace, req.Deployment)

	result, err := s.kedaManager.RemoveZeroScaling(ctx, req.Namespace, req.Deployment)
	if err != nil {
		return nil, fmt.Errorf("zero scaling removal failed: %w", err)
	}

	return result, nil
}

// === Test Tool Handlers ===

func (s *MCPServer) handleTestCreateDeployment(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req TestDeploymentRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse test deployment parameters: %w", err)
	}

	if req.Namespace == "" || req.Name == "" {
		return nil, fmt.Errorf("namespace and name are required")
	}

	if req.Replicas == 0 {
		req.Replicas = 1 // default
	}

	log.Printf("Creating test deployment %s/%s with %d replicas", req.Namespace, req.Name, req.Replicas)

	result, err := s.kedaManager.CreateTestDeployment(ctx, req.Namespace, req.Name, req.Replicas)
	if err != nil {
		return nil, fmt.Errorf("test deployment creation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleTestCreateService(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req TestServiceRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse test service parameters: %w", err)
	}

	if req.Namespace == "" || req.Name == "" || req.DeploymentName == "" {
		return nil, fmt.Errorf("namespace, name and deploymentName are required")
	}

	log.Printf("Creating test service %s/%s for deployment %s", req.Namespace, req.Name, req.DeploymentName)

	result, err := s.kedaManager.CreateTestService(ctx, req.Namespace, req.Name, req.DeploymentName)
	if err != nil {
		return nil, fmt.Errorf("test service creation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleTestCheckResources(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req TestResourceCheckRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse resource check parameters: %w", err)
	}

	if req.Namespace == "" || req.DeploymentName == "" || req.ServiceName == "" {
		return nil, fmt.Errorf("namespace, deploymentName and serviceName are required")
	}

	log.Printf("Checking resources in %s: deployment=%s service=%s", req.Namespace, req.DeploymentName, req.ServiceName)

	result, err := s.kedaManager.CheckTestResources(ctx, req.Namespace, req.DeploymentName, req.ServiceName)
	if err != nil {
		return nil, fmt.Errorf("resource check failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleTestSimulateTraffic(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req TestTrafficRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse traffic simulation parameters: %w", err)
	}

	if req.Namespace == "" || req.ServiceName == "" {
		return nil, fmt.Errorf("namespace and serviceName are required")
	}

	if req.RequestCount == 0 {
		req.RequestCount = 10 // default
	}

	log.Printf("Simulating %d requests to service %s/%s", req.RequestCount, req.Namespace, req.ServiceName)

	result, err := s.kedaManager.SimulateTestTraffic(ctx, req.Namespace, req.ServiceName, req.RequestCount)
	if err != nil {
		return nil, fmt.Errorf("traffic simulation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleTestCleanup(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req TestCleanupRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse cleanup parameters: %w", err)
	}

	if req.Namespace == "" {
		return nil, fmt.Errorf("namespace is required")
	}

	log.Printf("Cleaning up test resources in namespace %s", req.Namespace)

	result, err := s.kedaManager.CleanupTestResources(ctx, req.Namespace)
	if err != nil {
		return nil, fmt.Errorf("cleanup failed: %w", err)
	}

	return result, nil
}

// === CA Tool Handlers - Phase 1 ===

func (s *MCPServer) handleCAInstall(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req CAInstallRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse CA install parameters: %w", err)
	}

	if req.CloudProvider == "" {
		return nil, fmt.Errorf("cloudProvider is required")
	}

	if req.Version == "" {
		req.Version = "v1.21.0" // default
	}

	log.Printf("Installing CA: provider=%s version=%s", req.CloudProvider, req.Version)

	result, err := s.kedaManager.InstallCA(ctx, req.CloudProvider, req.Version)
	if err != nil {
		return nil, fmt.Errorf("CA installation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleCAStatus(ctx context.Context, params json.RawMessage) (interface{}, error) {
	log.Printf("Checking CA status")

	result, err := s.kedaManager.CheckCAStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("CA status check failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleCAScaleNodeGroup(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req CAScaleRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse CA scale parameters: %w", err)
	}

	if req.NodeGroup == "" {
		return nil, fmt.Errorf("nodeGroup is required")
	}

	log.Printf("Scaling node group: %+v", req)

	scaleReq := &autoscaler.CAScaleRequest{
		NodeGroup:   req.NodeGroup,
		MinSize:     req.MinSize,
		MaxSize:     req.MaxSize,
		DesiredSize: req.DesiredSize,
	}

	result, err := s.kedaManager.ScaleNodeGroup(ctx, scaleReq)
	if err != nil {
		return nil, fmt.Errorf("node group scaling failed: %w", err)
	}

	return result, nil
}

// === Webhook Tool Handlers ===

// WebhookValidateRequest represents webhook validation parameters
type WebhookValidateRequest struct {
	FullValidation bool `json:"fullValidation,omitempty"`
}

// WebhookCertGenerateRequest represents certificate generation parameters
type WebhookCertGenerateRequest struct {
	Namespace   string `json:"namespace,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
	CertDir     string `json:"certDir,omitempty"`
}

// WebhookDeployRequest represents webhook deployment parameters
type WebhookDeployRequest struct {
	Namespace    string `json:"namespace,omitempty"`
	ServiceName  string `json:"serviceName,omitempty"`
	Image        string `json:"image,omitempty"`
	Port         int32  `json:"port,omitempty"`
	AutoGenCerts bool   `json:"autoGenCerts,omitempty"`
}

func (s *MCPServer) handleWebhookValidate(ctx context.Context, params json.RawMessage) (interface{}, error) {
	if s.webhookValidator == nil {
		return nil, fmt.Errorf("webhook validator not available - webhook support not enabled")
	}

	var req WebhookValidateRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, fmt.Errorf("failed to parse webhook validation parameters: %w", err)
		}
	}

	log.Printf("Validating webhook configuration (fullValidation=%t)", req.FullValidation)

	// Start with basic validation
	validationResult := map[string]interface{}{
		"timestamp":      fmt.Sprintf("%v", ctx.Value("timestamp")),
		"validationType": "basic",
		"checks":         []map[string]interface{}{},
		"summary": map[string]interface{}{
			"total":   0,
			"passed":  0,
			"failed":  0,
			"skipped": 0,
		},
	}

	checks := validationResult["checks"].([]map[string]interface{})
	summary := validationResult["summary"].(map[string]interface{})

	// Check 1: TLS Certificate validation
	check1 := map[string]interface{}{
		"name":    "TLS Certificate Validation",
		"status":  "unknown",
		"message": "",
	}
	if err := s.webhookValidator.ValidateTLSCertificates(); err != nil {
		check1["status"] = "failed"
		check1["message"] = err.Error()
		summary["failed"] = summary["failed"].(int) + 1
	} else {
		check1["status"] = "passed"
		check1["message"] = "TLS certificates validation completed"
		summary["passed"] = summary["passed"].(int) + 1
	}
	checks = append(checks, check1)
	summary["total"] = summary["total"].(int) + 1

	// Check 2: Webhook configuration validation
	check2 := map[string]interface{}{
		"name":    "Webhook Configuration Validation",
		"status":  "unknown",
		"message": "",
	}
	if err := s.webhookValidator.ValidateWebhookConfiguration(ctx); err != nil {
		check2["status"] = "failed"
		check2["message"] = err.Error()
		summary["failed"] = summary["failed"].(int) + 1
	} else {
		check2["status"] = "passed"
		check2["message"] = "Webhook configuration is valid"
		summary["passed"] = summary["passed"].(int) + 1
	}
	checks = append(checks, check2)
	summary["total"] = summary["total"].(int) + 1

	// Check 3: Full validation (endpoint testing) - only if requested
	if req.FullValidation {
		validationResult["validationType"] = "comprehensive"
		check3 := map[string]interface{}{
			"name":    "Webhook Endpoint Testing",
			"status":  "unknown",
			"message": "",
		}
		if err := s.webhookValidator.ValidateWebhookEndpoint(ctx); err != nil {
			check3["status"] = "failed"
			check3["message"] = fmt.Sprintf("Endpoint test failed: %v", err)
			summary["failed"] = summary["failed"].(int) + 1
		} else {
			check3["status"] = "passed"
			check3["message"] = "Webhook endpoint is responding correctly"
			summary["passed"] = summary["passed"].(int) + 1
		}
		checks = append(checks, check3)
		summary["total"] = summary["total"].(int) + 1
	} else {
		// Mark endpoint testing as skipped
		check3 := map[string]interface{}{
			"name":    "Webhook Endpoint Testing",
			"status":  "skipped",
			"message": "Full validation not requested",
		}
		checks = append(checks, check3)
		summary["skipped"] = summary["skipped"].(int) + 1
		summary["total"] = summary["total"].(int) + 1
	}

	// Update the checks array in result
	validationResult["checks"] = checks

	// Overall success determination
	failed := summary["failed"].(int)
	validationResult["success"] = (failed == 0)

	if failed == 0 {
		validationResult["message"] = "All webhook validations passed successfully"
	} else {
		validationResult["message"] = fmt.Sprintf("Webhook validation completed with %d failures", failed)
	}

	log.Printf("Webhook validation completed: success=%t, passed=%d, failed=%d, skipped=%d",
		validationResult["success"], summary["passed"], summary["failed"], summary["skipped"])

	return validationResult, nil
}

func (s *MCPServer) handleWebhookCertGenerate(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req WebhookCertGenerateRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse webhook cert generate parameters: %w", err)
	}

	// Set defaults
	if req.Namespace == "" {
		req.Namespace = "keda-system"
	}
	if req.ServiceName == "" {
		req.ServiceName = "keda-webhook-server"
	}
	if req.CertDir == "" {
		req.CertDir = "/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/certs"
	}

	log.Printf("Generating TLS certificates for webhook: namespace=%s, service=%s, certDir=%s",
		req.Namespace, req.ServiceName, req.CertDir)

	// Generate certificates using the manager
	result, err := s.kedaManager.GenerateWebhookCertificates(ctx, req.Namespace, req.ServiceName, req.CertDir)
	if err != nil {
		return nil, fmt.Errorf("webhook certificate generation failed: %w", err)
	}

	return result, nil
}

func (s *MCPServer) handleWebhookDeploy(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var req WebhookDeployRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, fmt.Errorf("failed to parse webhook deploy parameters: %w", err)
	}

	// Set defaults
	if req.Namespace == "" {
		req.Namespace = "keda-system"
	}
	if req.ServiceName == "" {
		req.ServiceName = "keda-webhook-server"
	}
	if req.Port == 0 {
		req.Port = 9443
	}
	if req.Image == "" {
		req.Image = "keda-mcp-server:latest"
	}

	log.Printf("Deploying webhook server: namespace=%s, service=%s, port=%d, autoGenCerts=%t",
		req.Namespace, req.ServiceName, req.Port, req.AutoGenCerts)

	// Auto-generate certificates if requested
	if req.AutoGenCerts {
		certDir := "/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/certs"
		log.Printf("Auto-generating certificates in: %s", certDir)

		_, err := s.kedaManager.GenerateWebhookCertificates(ctx, req.Namespace, req.ServiceName, certDir)
		if err != nil {
			return nil, fmt.Errorf("auto certificate generation failed: %w", err)
		}
	}

	// Deploy webhook server and register MutatingAdmissionWebhook
	result, err := s.kedaManager.DeployWebhookServer(ctx, req.Namespace, req.ServiceName, req.Image, req.Port)
	if err != nil {
		return nil, fmt.Errorf("webhook deployment failed: %w", err)
	}

	return result, nil
}

// === MCP Protocol Implementation ===

// Run runs the MCP server with stdio transport
func (s *MCPServer) Run() error {
	log.Printf("Starting Enhanced KEDA+CA MCP server with stdio transport")
	log.Printf("Available tools (%d): %v", len(s.tools), s.getToolNames())

	// Simple stdio-based MCP implementation
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)

	for {
		var request MCPRequest
		if err := decoder.Decode(&request); err != nil {
			if err == io.EOF {
				break
			}
			s.sendError(encoder, fmt.Sprintf("Failed to decode request: %v", err))
			continue
		}

		response := s.handleRequest(context.Background(), &request)
		if err := encoder.Encode(response); err != nil {
			log.Printf("Failed to encode response: %v", err)
			continue
		}
	}

	return nil
}

// handleRequest processes MCP requests
func (s *MCPServer) handleRequest(ctx context.Context, request *MCPRequest) *MCPResponse {
	switch request.Method {
	case "tools/list":
		return s.handleListTools()
	case "tools/call":
		return s.handleToolCall(ctx, request.Params)
	case "initialize":
		return s.handleInitialize()
	default:
		return &MCPResponse{
			Success: false,
			Error:   fmt.Sprintf("Unknown method: %s", request.Method),
		}
	}
}

// ToolInfo represents tool information for MCP responses (without handler)
type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// handleListTools returns available tools
func (s *MCPServer) handleListTools() *MCPResponse {
	var tools []ToolInfo
	for _, tool := range s.tools {
		tools = append(tools, ToolInfo{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  tool.Parameters,
		})
	}

	return &MCPResponse{
		Success: true,
		Result: map[string]interface{}{
			"tools": tools,
		},
	}
}

// handleToolCall executes a tool
func (s *MCPServer) handleToolCall(ctx context.Context, params json.RawMessage) *MCPResponse {
	var req ToolRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return &MCPResponse{
			Success: false,
			Error:   fmt.Sprintf("Failed to parse tool call: %v", err),
		}
	}

	tool, exists := s.tools[req.Name]
	if !exists {
		return &MCPResponse{
			Success: false,
			Error:   fmt.Sprintf("Tool not found: %s", req.Name),
		}
	}

	result, err := tool.Handler(ctx, req.Arguments)
	if err != nil {
		return &MCPResponse{
			Success: false,
			Error:   err.Error(),
		}
	}

	return &MCPResponse{
		Success: true,
		Result:  result,
	}
}

// handleInitialize handles MCP initialization
func (s *MCPServer) handleInitialize() *MCPResponse {
	return &MCPResponse{
		Success: true,
		Result: map[string]interface{}{
			"protocolVersion": "0.1.0",
			"serverInfo": map[string]interface{}{
				"name":    "keda-ca-mcp-server", // Updated name
				"version": "1.1.0",              // Updated version for Phase 1
			},
			"capabilities": map[string]interface{}{
				"tools": map[string]bool{},
			},
		},
	}
}

// sendError sends error response
func (s *MCPServer) sendError(encoder *json.Encoder, message string) {
	response := &MCPResponse{
		Success: false,
		Error:   message,
	}
	encoder.Encode(response)
}

// getToolNames returns list of available tool names
func (s *MCPServer) getToolNames() []string {
	var names []string
	for name := range s.tools {
		names = append(names, name)
	}
	return names
}
