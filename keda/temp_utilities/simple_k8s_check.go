package main

import (
	"fmt"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <kubeconfig-path>\n", os.Args[0])
		os.Exit(1)
	}

	kubeconfigPath := os.Args[1]
	fmt.Printf("Testing kubeconfig: %s\n", kubeconfigPath)

	// Load kubeconfig using standard client-go method
	fmt.Println("1. Loading kubeconfig...")
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to build config: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("SUCCESS: Config loaded")

	// Create clientset
	fmt.Println("2. Creating clientset...")
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create clientset: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("SUCCESS: Clientset created")

	// Test server version
	fmt.Println("3. Testing server version...")
	version, err := clientset.Discovery().ServerVersion()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get server version: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("SUCCESS: Server version %s\n", version.String())
}
