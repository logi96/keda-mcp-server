// pkg/k8s/client.go - Enhanced Kubernetes client for KEDA MCP server with TLS fixes

package k8s

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Client wraps Kubernetes clients with configuration
type Client struct {
	Clientset     kubernetes.Interface
	DynamicClient dynamic.Interface
	RestConfig    *rest.Config
}

// NewClient creates a new Kubernetes client with automatic config discovery and TLS fixes
func NewClient() (*Client, error) {
	// First try with TLS fixes for better compatibility
	if client, err := NewFixedClient(); err == nil {
		return client.Client, nil
	}

	// Fallback to original implementation
	config, err := getKubeConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to get kubeconfig: %w", err)
	}

	return newClientFromConfig(config)
}

// newClientFromConfig creates client from rest config
func newClientFromConfig(config *rest.Config) (*Client, error) {
	// Create standard clientset
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes clientset: %w", err)
	}

	// Create dynamic client for KEDA CRDs
	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}

	return &Client{
		Clientset:     clientset,
		DynamicClient: dynamicClient,
		RestConfig:    config,
	}, nil
}

// getKubeConfig discovers and loads Kubernetes configuration (original implementation)
func getKubeConfig() (*rest.Config, error) {
	// 1. Try in-cluster configuration first
	if config, err := rest.InClusterConfig(); err == nil {
		return config, nil
	}

	// 2. Check KUBECONFIG environment variable
	if kubeconfig := os.Getenv("KUBECONFIG"); kubeconfig != "" {
		config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build config from KUBECONFIG: %w", err)
		}
		return config, nil
	}

	// 3. Try default ~/.kube/config location
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	kubeconfig := filepath.Join(homeDir, ".kube", "config")
	if _, err := os.Stat(kubeconfig); err == nil {
		config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build config from ~/.kube/config: %w", err)
		}
		return config, nil
	}

	return nil, fmt.Errorf("no valid kubeconfig found: tried in-cluster, KUBECONFIG env var, and ~/.kube/config")
}

// HealthCheck performs basic connectivity test with detailed error information
func (c *Client) HealthCheck(ctx context.Context) error {
	version, err := c.Clientset.Discovery().ServerVersion()
	if err != nil {
		return fmt.Errorf("kubernetes cluster health check failed: %w", err)
	}

	fmt.Printf("Kubernetes cluster connected successfully: %s\n", version.String())
	return nil
}

// DiagnoseConnection provides comprehensive connection diagnostics
func (c *Client) DiagnoseConnection(ctx context.Context) error {
	fmt.Println("=== Kubernetes Connection Diagnostics ===")

	// 1. Server version check
	fmt.Print("1. Checking server version... ")
	version, err := c.Clientset.Discovery().ServerVersion()
	if err != nil {
		fmt.Printf("FAILED: %v\n", err)
		return err
	}
	fmt.Printf("SUCCESS: %s\n", version.String())

	// 2. API resources check
	fmt.Print("2. Checking API resources... ")
	_, err = c.Clientset.Discovery().ServerPreferredResources()
	if err != nil {
		fmt.Printf("FAILED: %v\n", err)
		return err
	}
	fmt.Println("SUCCESS")

	// 3. Namespace access check
	fmt.Print("3. Checking namespace access... ")
	_, err = c.Clientset.CoreV1().Namespaces().List(ctx, metav1.ListOptions{Limit: 1})
	if err != nil {
		fmt.Printf("FAILED: %v\n", err)
		return err
	}
	fmt.Println("SUCCESS")

	// 4. KEDA CRDs check
	fmt.Print("4. Checking KEDA CRDs... ")
	err = c.checkKEDACRDs(ctx)
	if err != nil {
		fmt.Printf("WARNING: %v\n", err)
	} else {
		fmt.Println("SUCCESS")
	}

	fmt.Println("=== Diagnostics Complete ===")
	return nil
}

// checkKEDACRDs checks if KEDA CRDs are available
func (c *Client) checkKEDACRDs(ctx context.Context) error {
	// Check for ScaledObject CRD
	_, err := c.Clientset.Discovery().ServerResourcesForGroupVersion("keda.sh/v1alpha1")
	if err != nil {
		return fmt.Errorf("KEDA CRDs not found: %w", err)
	}
	return nil
}
