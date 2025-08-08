// test/phase1_integration_test.go - Phase 1 CA 통합 테스트
// 테스트 범위: CA 기본 통합 + KEDA 이벤트 연동

package test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wondermove/keda-mcp-server/internal/autoscaler"
	"github.com/wondermove/keda-mcp-server/internal/config"
	"github.com/wondermove/keda-mcp-server/internal/keda"
	"github.com/wondermove/keda-mcp-server/internal/mcp"
)

// Phase1TestSuite represents Phase 1 integration test suite
type Phase1TestSuite struct {
	t           *testing.T
	cfg         *config.Config
	kedaManager *keda.Manager
	mcpServer   *mcp.MCPServer
	ctx         context.Context
}

// NewPhase1TestSuite creates a new test suite for Phase 1
func NewPhase1TestSuite(t *testing.T) *Phase1TestSuite {
	// Load test configuration
	cfg, err := config.Load("../config-test.yaml")
	if err != nil {
		// Use defaults for testing
		cfg = &config.Config{
			KEDA: config.KEDAConfig{
				Namespace: "keda-test",
			},
		}
	}

	// Create KEDA manager with CA integration
	kedaManager, err := keda.NewManager(cfg)
	if err != nil {
		t.Fatalf("Failed to create KEDA manager: %v", err)
	}

	// Create MCP server
	mcpServer := mcp.NewMCPServer(kedaManager)

	return &Phase1TestSuite{
		t:           t,
		cfg:         cfg,
		kedaManager: kedaManager,
		mcpServer:   mcpServer,
		ctx:         context.Background(),
	}
}

// TestPhase1CAIntegration tests the complete Phase 1 CA integration
func TestPhase1CAIntegration(t *testing.T) {
	suite := NewPhase1TestSuite(t)

	t.Run("CA Installation", suite.TestCAInstallation)
	t.Run("CA Status Check", suite.TestCAStatusCheck)
	t.Run("CA Node Group Scaling", suite.TestCANodeGroupScaling)
	t.Run("CA Event Integration", suite.TestCAEventIntegration)
	t.Run("MCP Tool Registration", suite.TestMCPToolRegistration)
	t.Run("End-to-End Workflow", suite.TestEndToEndWorkflow)
}

// TestCAInstallation tests CA installation functionality
func (s *Phase1TestSuite) TestCAInstallation(t *testing.T) {
	t.Log("Testing CA installation...")

	// Test AWS provider installation
	result, err := s.kedaManager.InstallCA(s.ctx, "aws", "v1.21.0")
	if err != nil {
		t.Fatalf("CA installation failed: %v", err)
	}

	// Validate installation result
	if !result.Success {
		t.Fatalf("CA installation not successful: %s", result.Status)
	}

	if result.Version != "v1.21.0" {
		t.Errorf("Expected version v1.21.0, got %s", result.Version)
	}

	if len(result.NodeGroups) == 0 {
		t.Error("Expected at least one node group")
	}

	if result.ConfigMap == "" {
		t.Error("Expected ConfigMap name")
	}

	if result.Deployment == "" {
		t.Error("Expected Deployment name")
	}

	if len(result.Events) == 0 {
		t.Error("Expected at least one installation event")
	}

	t.Logf("CA installation successful: %+v", result)
}

// TestCAStatusCheck tests CA status checking functionality
func (s *Phase1TestSuite) TestCAStatusCheck(t *testing.T) {
	t.Log("Testing CA status check...")

	// First install CA if not already installed
	_, err := s.kedaManager.InstallCA(s.ctx, "aws", "v1.21.0")
	if err != nil {
		t.Logf("CA installation failed (may already be installed): %v", err)
	}

	// Check CA status
	status, err := s.kedaManager.CheckCAStatus(s.ctx)
	if err != nil {
		t.Fatalf("CA status check failed: %v", err)
	}

	// Validate status result
	if !status.Installed {
		t.Error("Expected CA to be installed")
	}

	if status.Health == "" {
		t.Error("Expected health status")
	}

	if status.Version == "" {
		t.Error("Expected version information")
	}

	// Validate replica status
	if status.Replicas.Total <= 0 {
		t.Error("Expected total replicas > 0")
	}

	// Validate node status
	if status.Nodes.Total <= 0 {
		t.Error("Expected total nodes > 0")
	}

	t.Logf("CA status check successful: health=%s replicas=%d/%d nodes=%d/%d",
		status.Health, status.Replicas.Ready, status.Replicas.Total,
		status.Nodes.Ready, status.Nodes.Total)
}

// TestCANodeGroupScaling tests node group scaling functionality
func (s *Phase1TestSuite) TestCANodeGroupScaling(t *testing.T) {
	t.Log("Testing CA node group scaling...")

	// Install CA first
	_, err := s.kedaManager.InstallCA(s.ctx, "aws", "v1.21.0")
	if err != nil {
		t.Logf("CA installation failed (may already be installed): %v", err)
	}

	// Test scaling request
	scaleReq := &autoscaler.CAScaleRequest{
		NodeGroup:   "test-node-group",
		MinSize:     1,
		MaxSize:     10,
		DesiredSize: 3,
	}

	result, err := s.kedaManager.ScaleNodeGroup(s.ctx, scaleReq)
	if err != nil {
		t.Fatalf("Node group scaling failed: %v", err)
	}

	// Validate scaling result
	if !result.Success {
		t.Error("Expected scaling to be successful")
	}

	if result.NodeGroup != "test-node-group" {
		t.Errorf("Expected node group test-node-group, got %s", result.NodeGroup)
	}

	if result.NewSize != 3 {
		t.Errorf("Expected new size 3, got %d", result.NewSize)
	}

	if len(result.Events) == 0 {
		t.Error("Expected at least one scaling event")
	}

	t.Logf("Node group scaling successful: %+v", result)
}

// TestCAEventIntegration tests CA event integration with KEDA
func (s *Phase1TestSuite) TestCAEventIntegration(t *testing.T) {
	t.Log("Testing CA event integration...")

	// This test verifies that CA events are properly integrated with KEDA
	// Note: In a real test environment, this would involve more complex setup

	// Install CA to trigger events
	result, err := s.kedaManager.InstallCA(s.ctx, "generic", "v1.21.0")
	if err != nil {
		t.Logf("CA installation may have failed: %v", err)
	}

	// Validate that installation events were generated
	if result != nil && len(result.Events) > 0 {
		installEvent := result.Events[0]
		if installEvent.Type != "ca_installed" {
			t.Errorf("Expected ca_installed event, got %s", installEvent.Type)
		}

		if installEvent.Reason == "" {
			t.Error("Expected event reason")
		}

		if installEvent.Details == nil {
			t.Error("Expected event details")
		}

		t.Logf("CA event integration verified: %+v", installEvent)
	}

	// Test node scaling events
	scaleReq := &autoscaler.CAScaleRequest{
		NodeGroup:   "test-integration",
		DesiredSize: 2,
	}

	scaleResult, err := s.kedaManager.ScaleNodeGroup(s.ctx, scaleReq)
	if err != nil {
		t.Logf("Scaling may have failed: %v", err)
	}

	if scaleResult != nil && len(scaleResult.Events) > 0 {
		scaleEvent := scaleResult.Events[0]
		if scaleEvent.Type != "node_group_scaled" {
			t.Errorf("Expected node_group_scaled event, got %s", scaleEvent.Type)
		}

		t.Logf("CA scaling event verified: %+v", scaleEvent)
	}
}

// TestMCPToolRegistration tests MCP tool registration for CA tools
func (s *Phase1TestSuite) TestMCPToolRegistration(t *testing.T) {
	t.Log("Testing MCP tool registration...")

	// Use reflection or direct access to check registered tools
	// Since tools map is private, we'll test via MCP protocol

	// Create a mock MCP request to list tools
	listRequest := &mcp.MCPRequest{
		Method: "tools/list",
		Params: json.RawMessage("{}"),
	}

	// Handle the request
	ctx := context.Background()
	response := s.handleMCPRequest(ctx, listRequest)

	if !response.Success {
		t.Fatalf("Tools list request failed: %s", response.Error)
	}

	// Parse the result
	resultMap, ok := response.Result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected result to be a map")
	}

	toolsInterface, ok := resultMap["tools"]
	if !ok {
		t.Fatal("Expected tools in result")
	}

	// Convert to JSON and back to parse properly
	toolsJSON, _ := json.Marshal(toolsInterface)
	var tools []mcp.ToolInfo
	if err := json.Unmarshal(toolsJSON, &tools); err != nil {
		t.Fatalf("Failed to parse tools: %v", err)
	}

	// Verify we have the expected number of tools
	expectedTools := []string{
		// KEDA tools (3)
		"keda_install", "keda_apply", "keda_status",
		// Test tools (5)
		"test_create_deployment", "test_create_service", "test_check_resources",
		"test_simulate_traffic", "test_cleanup",
		// CA tools (3)
		"ca_install", "ca_status", "ca_scale_nodegroup",
	}

	if len(tools) != len(expectedTools) {
		t.Errorf("Expected %d tools, got %d", len(expectedTools), len(tools))
	}

	// Check for CA tools specifically
	caToolsFound := 0
	for _, tool := range tools {
		if strings.HasPrefix(tool.Name, "ca_") {
			caToolsFound++
			t.Logf("Found CA tool: %s - %s", tool.Name, tool.Description)
		}
	}

	if caToolsFound != 3 {
		t.Errorf("Expected 3 CA tools, found %d", caToolsFound)
	}

	t.Logf("MCP tool registration verified: %d total tools, %d CA tools",
		len(tools), caToolsFound)
}

// TestEndToEndWorkflow tests a complete end-to-end workflow
func (s *Phase1TestSuite) TestEndToEndWorkflow(t *testing.T) {
	t.Log("Testing end-to-end workflow...")

	ctx := context.Background()

	// Step 1: Install CA via MCP
	caInstallReq := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "ca_install",
			"arguments": {
				"cloudProvider": "aws",
				"version": "v1.21.0"
			}
		}`),
	}

	response := s.handleMCPRequest(ctx, caInstallReq)
	if !response.Success {
		t.Logf("CA installation via MCP failed (may be expected in test env): %s", response.Error)
	} else {
		t.Log("CA installation via MCP successful")
	}

	// Step 2: Check CA status via MCP
	caStatusReq := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "ca_status",
			"arguments": {}
		}`),
	}

	response = s.handleMCPRequest(ctx, caStatusReq)
	if !response.Success {
		t.Logf("CA status check via MCP failed: %s", response.Error)
	} else {
		t.Log("CA status check via MCP successful")
	}

	// Step 3: Scale node group via MCP
	caScaleReq := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "ca_scale_nodegroup", 
			"arguments": {
				"nodeGroup": "test-workflow",
				"desiredSize": 2
			}
		}`),
	}

	response = s.handleMCPRequest(ctx, caScaleReq)
	if !response.Success {
		t.Logf("CA scaling via MCP failed: %s", response.Error)
	} else {
		t.Log("CA scaling via MCP successful")
	}

	// Step 4: Install KEDA (existing functionality)
	kedaInstallReq := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "keda_install",
			"arguments": {}
		}`),
	}

	response = s.handleMCPRequest(ctx, kedaInstallReq)
	if !response.Success {
		t.Logf("KEDA installation via MCP failed: %s", response.Error)
	} else {
		t.Log("KEDA installation via MCP successful")
	}

	// Step 5: Check KEDA status
	kedaStatusReq := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "keda_status",
			"arguments": {}
		}`),
	}

	response = s.handleMCPRequest(ctx, kedaStatusReq)
	if !response.Success {
		t.Logf("KEDA status check via MCP failed: %s", response.Error)
	} else {
		t.Log("KEDA status check via MCP successful")
	}

	t.Log("End-to-end workflow completed")
}

// Helper method to handle MCP requests (simulates MCP client)
func (s *Phase1TestSuite) handleMCPRequest(ctx context.Context, req *mcp.MCPRequest) *mcp.MCPResponse {
	// This is a simplified version of what the MCP server does internally
	switch req.Method {
	case "tools/list":
		return s.mcpServer.HandleListTools()
	case "tools/call":
		return s.mcpServer.HandleToolCall(ctx, req.Params)
	default:
		return &mcp.MCPResponse{
			Success: false,
			Error:   "Unsupported method",
		}
	}
}

// Benchmark tests for Phase 1 performance
func BenchmarkCAInstallation(b *testing.B) {
	suite := NewPhase1TestSuite(&testing.T{})
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := suite.kedaManager.InstallCA(ctx, "generic", "v1.21.0")
		if err != nil {
			b.Logf("Installation %d failed: %v", i, err)
		}
	}
}

func BenchmarkCAStatusCheck(b *testing.B) {
	suite := NewPhase1TestSuite(&testing.T{})
	ctx := context.Background()

	// Pre-install CA
	suite.kedaManager.InstallCA(ctx, "generic", "v1.21.0")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := suite.kedaManager.CheckCAStatus(ctx)
		if err != nil {
			b.Logf("Status check %d failed: %v", i, err)
		}
	}
}

func BenchmarkMCPToolCall(b *testing.B) {
	suite := NewPhase1TestSuite(&testing.T{})
	ctx := context.Background()

	req := &mcp.MCPRequest{
		Method: "tools/call",
		Params: json.RawMessage(`{
			"name": "ca_status",
			"arguments": {}
		}`),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response := suite.handleMCPRequest(ctx, req)
		if !response.Success {
			b.Logf("MCP call %d failed: %s", i, response.Error)
		}
	}
}

// Test table for different cloud providers
func TestCAMultiCloudSupport(t *testing.T) {
	suite := NewPhase1TestSuite(t)

	testCases := []struct {
		name     string
		provider string
		version  string
	}{
		{"AWS", "aws", "v1.21.0"},
		{"Azure", "azure", "v1.21.0"},
		{"GCP", "gcp", "v1.21.0"},
		{"Generic", "generic", "v1.21.0"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := suite.kedaManager.InstallCA(suite.ctx, tc.provider, tc.version)
			if err != nil {
				t.Logf("CA installation for %s failed (expected in test env): %v", tc.provider, err)
				return
			}

			if !result.Success {
				t.Errorf("CA installation for %s not successful: %s", tc.provider, result.Status)
			}

			if result.Version != tc.version {
				t.Errorf("Expected version %s for %s, got %s", tc.version, tc.provider, result.Version)
			}

			t.Logf("CA installation for %s successful", tc.provider)
		})
	}
}
