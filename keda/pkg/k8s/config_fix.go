// pkg/k8s/config_fix.go - TLS private key parsing fixes for client-go compatibility
package k8s

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// FixedClient provides enhanced Kubernetes client with TLS compatibility fixes
type FixedClient struct {
	*Client
}

// NewFixedClient creates a Kubernetes client with TLS parsing fixes
func NewFixedClient() (*FixedClient, error) {
	config, err := getFixedKubeConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to get fixed kubeconfig: %w", err)
	}

	client, err := newClientFromConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create client from fixed config: %w", err)
	}

	return &FixedClient{Client: client}, nil
}

// getFixedKubeConfig discovers and loads Kubernetes configuration with TLS fixes
func getFixedKubeConfig() (*rest.Config, error) {
	// 1. Try in-cluster configuration first
	if config, err := rest.InClusterConfig(); err == nil {
		return config, nil
	}

	// 2. Check KUBECONFIG environment variable
	if kubeconfig := os.Getenv("KUBECONFIG"); kubeconfig != "" {
		return buildFixedConfigFromFlags("", kubeconfig)
	}

	// 3. Try default ~/.kube/config location
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	kubeconfig := filepath.Join(homeDir, ".kube", "config")
	if _, err := os.Stat(kubeconfig); err == nil {
		return buildFixedConfigFromFlags("", kubeconfig)
	}

	return nil, fmt.Errorf("no valid kubeconfig found: tried in-cluster, KUBECONFIG env var, and ~/.kube/config")
}

// buildFixedConfigFromFlags builds config with TLS private key parsing fixes
func buildFixedConfigFromFlags(masterUrl, kubeconfigPath string) (*rest.Config, error) {
	// Load raw kubeconfig
	config, err := clientcmd.LoadFromFile(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	// Apply TLS private key fixes to all users
	if err := fixTLSPrivateKeys(config); err != nil {
		return nil, fmt.Errorf("failed to fix TLS private keys: %w", err)
	}

	// Build rest config from fixed kubeconfig
	clientConfig := clientcmd.NewDefaultClientConfig(*config, &clientcmd.ConfigOverrides{})
	restConfig, err := clientConfig.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to build rest config: %w", err)
	}

	return restConfig, nil
}

// fixTLSPrivateKeys fixes all TLS private key parsing issues in kubeconfig
func fixTLSPrivateKeys(config *clientcmdapi.Config) error {
	for userName, authInfo := range config.AuthInfos {
		// Process client-key-data (base64 encoded private key)
		if len(authInfo.ClientKeyData) > 0 {
			fixedKeyData, err := fixPrivateKeyData(authInfo.ClientKeyData)
			if err != nil {
				return fmt.Errorf("failed to fix private key for user %s: %w", userName, err)
			}
			authInfo.ClientKeyData = fixedKeyData
		}

		// Process client-key (private key file path)
		if authInfo.ClientKey != "" {
			if err := fixPrivateKeyFile(authInfo.ClientKey); err != nil {
				return fmt.Errorf("failed to fix private key file for user %s: %w", userName, err)
			}
		}
	}
	return nil
}

// fixPrivateKeyData fixes base64 encoded private key data
func fixPrivateKeyData(keyData []byte) ([]byte, error) {
	// Decode base64 to get PEM data
	pemData, err := base64.StdEncoding.DecodeString(string(keyData))
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 private key: %w", err)
	}

	// Parse and reformat the private key
	fixedPemData, err := parseAndFixPrivateKey(pemData)
	if err != nil {
		return nil, fmt.Errorf("failed to parse and fix private key: %w", err)
	}

	// Re-encode to base64
	return []byte(base64.StdEncoding.EncodeToString(fixedPemData)), nil
}

// fixPrivateKeyFile fixes private key file on disk
func fixPrivateKeyFile(keyPath string) error {
	// Read existing private key file
	pemData, err := os.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("failed to read private key file: %w", err)
	}

	// Parse and reformat the private key
	fixedPemData, err := parseAndFixPrivateKey(pemData)
	if err != nil {
		return fmt.Errorf("failed to parse and fix private key: %w", err)
	}

	// Write fixed private key back to file
	if err := os.WriteFile(keyPath, fixedPemData, 0600); err != nil {
		return fmt.Errorf("failed to write fixed private key file: %w", err)
	}

	return nil
}

// parseAndFixPrivateKey parses private key and converts to client-go compatible format
func parseAndFixPrivateKey(pemData []byte) ([]byte, error) {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}

	switch block.Type {
	case "RSA PRIVATE KEY":
		// PKCS#1 format - parse and convert to PKCS#8
		return convertPKCS1ToPKCS8(block.Bytes)
	case "PRIVATE KEY":
		// PKCS#8 format - validate and return as-is
		return validatePKCS8Key(block.Bytes, pemData)
	default:
		return nil, fmt.Errorf("unsupported private key type: %s", block.Type)
	}
}

// convertPKCS1ToPKCS8 converts PKCS#1 RSA private key to PKCS#8 format
func convertPKCS1ToPKCS8(pkcs1Data []byte) ([]byte, error) {
	// Parse PKCS#1 RSA private key
	rsaKey, err := x509.ParsePKCS1PrivateKey(pkcs1Data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse PKCS#1 private key: %w", err)
	}

	// Convert to PKCS#8 format
	pkcs8Data, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal PKCS#8 private key: %w", err)
	}

	// Create PEM block
	pemBlock := &pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: pkcs8Data,
	}

	return pem.EncodeToMemory(pemBlock), nil
}

// validatePKCS8Key validates PKCS#8 private key and returns original if valid
func validatePKCS8Key(pkcs8Data []byte, originalPemData []byte) ([]byte, error) {
	// Parse PKCS#8 private key to validate
	_, err := x509.ParsePKCS8PrivateKey(pkcs8Data)
	if err != nil {
		return nil, fmt.Errorf("failed to validate PKCS#8 private key: %w", err)
	}

	// If validation passes, return original PEM data
	return originalPemData, nil
}

// DiagnosePrivateKey provides detailed diagnostics for private key issues
func DiagnosePrivateKey(kubeconfigPath string) error {
	config, err := clientcmd.LoadFromFile(kubeconfigPath)
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	fmt.Printf("=== TLS Private Key Diagnostics ===\n")
	fmt.Printf("Kubeconfig: %s\n", kubeconfigPath)
	fmt.Printf("Users found: %d\n\n", len(config.AuthInfos))

	for userName, authInfo := range config.AuthInfos {
		fmt.Printf("User: %s\n", userName)

		if len(authInfo.ClientKeyData) > 0 {
			fmt.Printf("  - Has client-key-data (base64 encoded)\n")
			if err := diagnoseKeyData(authInfo.ClientKeyData); err != nil {
				fmt.Printf("  - ERROR: %v\n", err)
			} else {
				fmt.Printf("  - VALID: Private key data parsed successfully\n")
			}
		}

		if authInfo.ClientKey != "" {
			fmt.Printf("  - Has client-key file: %s\n", authInfo.ClientKey)
			if err := diagnoseKeyFile(authInfo.ClientKey); err != nil {
				fmt.Printf("  - ERROR: %v\n", err)
			} else {
				fmt.Printf("  - VALID: Private key file parsed successfully\n")
			}
		}
		fmt.Println()
	}

	return nil
}

// diagnoseKeyData diagnoses base64 encoded private key data
func diagnoseKeyData(keyData []byte) error {
	pemData, err := base64.StdEncoding.DecodeString(string(keyData))
	if err != nil {
		return fmt.Errorf("base64 decode failed: %w", err)
	}

	return diagnosePrivateKeyPEM(pemData)
}

// diagnoseKeyFile diagnoses private key file
func diagnoseKeyFile(keyPath string) error {
	pemData, err := os.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("file read failed: %w", err)
	}

	return diagnosePrivateKeyPEM(pemData)
}

// diagnosePrivateKeyPEM diagnoses PEM private key data
func diagnosePrivateKeyPEM(pemData []byte) error {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return fmt.Errorf("PEM decode failed")
	}

	fmt.Printf("    - PEM Type: %s\n", block.Type)
	fmt.Printf("    - PEM Bytes: %d\n", len(block.Bytes))

	switch block.Type {
	case "RSA PRIVATE KEY":
		_, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return fmt.Errorf("PKCS#1 parse failed: %w", err)
		}
		fmt.Printf("    - Format: PKCS#1 (valid but may cause client-go issues)\n")
	case "PRIVATE KEY":
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return fmt.Errorf("PKCS#8 parse failed: %w", err)
		}
		switch key.(type) {
		case *rsa.PrivateKey:
			fmt.Printf("    - Format: PKCS#8 RSA (client-go compatible)\n")
		default:
			fmt.Printf("    - Format: PKCS#8 (non-RSA)\n")
		}
	default:
		return fmt.Errorf("unsupported key type: %s", block.Type)
	}

	return nil
}
