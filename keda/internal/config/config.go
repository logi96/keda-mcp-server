// internal/config/config.go - Independent configuration management for KEDA MCP server

package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

// Config holds all configuration for KEDA MCP server
type Config struct {
	MCP        MCPConfig        `yaml:"mcp"`
	KEDA       KEDAConfig       `yaml:"keda"`
	Kubernetes KubernetesConfig `yaml:"kubernetes"`
	Webhook    WebhookConfig    `yaml:"webhook"`
}

// MCPConfig holds MCP server configuration
type MCPConfig struct {
	Transport string `yaml:"transport"` // "stdio" or "http"
	Port      int    `yaml:"port"`      // HTTP port when transport is "http"
}

// KEDAConfig holds KEDA-specific configuration
type KEDAConfig struct {
	Namespace string          `yaml:"namespace"`
	Version   VersionConfig   `yaml:"version"`
	Scaling   ScalingConfig   `yaml:"scaling"`
	HTTPAddon HTTPAddonConfig `yaml:"httpAddon"`
}

// VersionConfig holds version information
type VersionConfig struct {
	AutoDetect bool   `yaml:"autoDetect"`
	Core       string `yaml:"core"`
	HTTPAddon  string `yaml:"httpAddon"`
}

// ScalingConfig holds default scaling parameters
type ScalingConfig struct {
	DefaultMinReplicas int32 `yaml:"defaultMinReplicas"`
	DefaultMaxReplicas int32 `yaml:"defaultMaxReplicas"`
	ScaledownPeriod    int32 `yaml:"scaledownPeriod"`
	TargetConcurrency  int32 `yaml:"targetConcurrency"`
}

// HTTPAddonConfig holds HTTP Add-on specific settings
type HTTPAddonConfig struct {
	Enabled     bool              `yaml:"enabled"`
	Interceptor InterceptorConfig `yaml:"interceptor"`
}

// InterceptorConfig holds interceptor settings
type InterceptorConfig struct {
	MinReplicas int32 `yaml:"minReplicas"`
	MaxReplicas int32 `yaml:"maxReplicas"`
}

// KubernetesConfig holds Kubernetes connection settings
type KubernetesConfig struct {
	Kubeconfig string `yaml:"kubeconfig"`
	Context    string `yaml:"context"`
}

// WebhookConfig holds Mutating Admission Webhook settings
type WebhookConfig struct {
	Enabled             bool           `yaml:"enabled"`
	Port                int            `yaml:"port"`
	CertDir             string         `yaml:"certDir"`
	TLSCertFile         string         `yaml:"tlsCertFile"`
	TLSPrivateKeyFile   string         `yaml:"tlsPrivateKeyFile"`
	GracefulTermination GracefulConfig `yaml:"gracefulTermination"`
	WebhookName         string         `yaml:"webhookName"`
	WebhookNamespace    string         `yaml:"webhookNamespace"`
	FailurePolicy       string         `yaml:"failurePolicy"`
}

// GracefulConfig holds graceful termination settings
type GracefulConfig struct {
	Enabled                       bool   `yaml:"enabled"`
	TerminationGracePeriodSeconds int32  `yaml:"terminationGracePeriodSeconds"`
	PreStopDelaySeconds           int32  `yaml:"preStopDelaySeconds"`
	AnnotationKey                 string `yaml:"annotationKey"`
}

// Load reads configuration from file path or environment
func Load(path string) (*Config, error) {
	// 1. Determine config file path
	if path == "" {
		path = os.Getenv("KEDA_MCP_CONFIG")
		if path == "" {
			path = "config.yaml"
		}
	}

	// 2. Try to read config file
	data, err := os.ReadFile(path)
	if err != nil {
		// If file doesn't exist, use defaults
		return defaultConfig(), nil
	}

	// 3. Parse YAML config
	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	// 4. Apply environment variable overrides
	applyEnvOverrides(&config)

	return &config, nil
}

// defaultConfig returns sensible defaults
func defaultConfig() *Config {
	return &Config{
		MCP: MCPConfig{
			Transport: "stdio",
			Port:      3333,
		},
		KEDA: KEDAConfig{
			Namespace: "keda",
			Version: VersionConfig{
				AutoDetect: true,
				Core:       "2.16.0",
				HTTPAddon:  "0.9.0",
			},
			Scaling: ScalingConfig{
				DefaultMinReplicas: 0, // Zero scaling
				DefaultMaxReplicas: 10,
				ScaledownPeriod:    180, // 3 minutes
				TargetConcurrency:  100,
			},
			HTTPAddon: HTTPAddonConfig{
				Enabled: true,
				Interceptor: InterceptorConfig{
					MinReplicas: 1,
					MaxReplicas: 50,
				},
			},
		},
		Kubernetes: KubernetesConfig{
			Kubeconfig: "", // Auto-discover
			Context:    "", // Use default
		},
		Webhook: WebhookConfig{
			Enabled:           false, // Disabled by default
			Port:              9443,  // Standard webhook port
			CertDir:           "/tmp/k8s-webhook-server/serving-certs",
			TLSCertFile:       "tls.crt",
			TLSPrivateKeyFile: "tls.key",
			WebhookName:       "graceful-termination-webhook",
			WebhookNamespace:  "keda-system",
			FailurePolicy:     "Ignore", // Safe default - don't block if webhook fails
			GracefulTermination: GracefulConfig{
				Enabled:                       true,
				TerminationGracePeriodSeconds: 60, // 1 minute graceful shutdown
				PreStopDelaySeconds:           30, // 30 seconds preStop delay
				AnnotationKey:                 "skuber-plus.io/graceful-termination",
			},
		},
	}
}

// applyEnvOverrides applies environment variable overrides
func applyEnvOverrides(config *Config) {
	// MCP overrides
	if transport := os.Getenv("MCP_TRANSPORT"); transport != "" {
		config.MCP.Transport = transport
	}

	// KEDA overrides
	if namespace := os.Getenv("KEDA_NAMESPACE"); namespace != "" {
		config.KEDA.Namespace = namespace
	}

	// Kubernetes overrides
	if kubeconfig := os.Getenv("KUBECONFIG"); kubeconfig != "" {
		config.Kubernetes.Kubeconfig = kubeconfig
	}

	// Webhook overrides
	if enabled := os.Getenv("WEBHOOK_ENABLED"); enabled == "true" {
		config.Webhook.Enabled = true
	} else if enabled == "false" {
		config.Webhook.Enabled = false
	}

	if certDir := os.Getenv("WEBHOOK_CERT_DIR"); certDir != "" {
		config.Webhook.CertDir = certDir
	}

	if namespace := os.Getenv("WEBHOOK_NAMESPACE"); namespace != "" {
		config.Webhook.WebhookNamespace = namespace
	}
}
