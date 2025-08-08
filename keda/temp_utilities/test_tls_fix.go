package main

import (
	"context"
	"fmt"
	"github.com/wondermove/keda-mcp-server/pkg/k8s"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <kubeconfig-path>\n", os.Args[0])
		os.Exit(1)
	}

	kubeconfigPath := os.Args[1]
	fmt.Printf("Diagnosing kubeconfig: %s\n\n", kubeconfigPath)

	// Run TLS diagnostics
	if err := k8s.DiagnosePrivateKey(kubeconfigPath); err != nil {
		fmt.Fprintf(os.Stderr, "Diagnostics failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("\n=== Testing Fixed Client Creation ===")
	// Try to create fixed client
	client, err := k8s.NewFixedClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Fixed client creation failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("SUCCESS: Fixed client created successfully")

	// Test connection
	if err := client.HealthCheck(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "Connection test failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("SUCCESS: Kubernetes connection test passed")
}
