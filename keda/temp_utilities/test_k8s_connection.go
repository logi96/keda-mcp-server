// test_k8s_connection.go - Simple test to verify Kubernetes connection
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"
)

func main() {
	fmt.Println("=== MCP Server Kubernetes Connection Test ===")

	// Check KUBECONFIG
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		kubeconfig = "~/.kube/config"
	}
	fmt.Printf("Using KUBECONFIG: %s\n\n", kubeconfig)

	// Test 1: Try standard client first
	fmt.Println("Test 1: Standard Kubernetes Client")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := k8s.NewClient()
	if err != nil {
		fmt.Printf("❌ Standard client failed: %v\n", err)

		// Test 2: Try fixed client
		fmt.Println("\nTest 2: Fixed TLS Client")
		fixedClient, fixErr := k8s.NewFixedClient()
		if fixErr != nil {
			log.Fatalf("❌ Both clients failed - Standard: %v, Fixed: %v", err, fixErr)
		}

		fmt.Println("✅ Fixed client created successfully!")
		client = fixedClient.Client
	} else {
		fmt.Println("✅ Standard client created successfully!")
	}

	// Health check
	fmt.Println("\n=== Health Check ===")
	if err := client.HealthCheck(ctx); err != nil {
		log.Fatalf("❌ Health check failed: %v", err)
	}

	// Comprehensive diagnostics
	fmt.Println("\n=== Connection Diagnostics ===")
	if err := client.DiagnoseConnection(ctx); err != nil {
		log.Fatalf("❌ Diagnostics failed: %v", err)
	}

	fmt.Println("\n🎉 SUCCESS: MCP server can connect to Kubernetes cluster!")
	fmt.Println("✅ TLS private key parsing issue resolved")
	fmt.Println("✅ All connectivity tests passed")
	fmt.Println("✅ MCP server is ready for deployment")
}
