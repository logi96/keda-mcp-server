// internal/webhook/dynamic_rules.go - Dynamic detection rules loader

package webhook

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// DynamicRulesConfig represents the configuration structure for detection rules
type DynamicRulesConfig struct {
	Version      string                 `yaml:"version"`
	LastUpdated  string                 `yaml:"lastUpdated"`
	DetectionRules []DynamicDetectionRule `yaml:"detectionRules"`
	CustomRules    []DynamicDetectionRule `yaml:"customRules"`
	Options        RulesOptions           `yaml:"options"`
}

// DynamicDetectionRule represents a single detection rule from config
type DynamicDetectionRule struct {
	ServerType               string   `yaml:"serverType"`
	Priority                 int      `yaml:"priority"`
	Patterns                 []string `yaml:"patterns"`
	Description              string   `yaml:"description"`
	GracefulShutdownCommands []string `yaml:"gracefulShutdownCommands"`
}

// RulesOptions represents configuration options
type RulesOptions struct {
	LongestMatchFirst      bool                       `yaml:"longestMatchFirst"`
	ConfidenceThresholds   ConfidenceThresholds       `yaml:"confidenceThresholds"`
	GracefulShutdownTimeout int                        `yaml:"gracefulShutdownTimeout"`
	EnableCache            bool                       `yaml:"enableCache"`
	CacheTimeout           int                        `yaml:"cacheTimeout"`
}

// ConfidenceThresholds defines confidence levels
type ConfidenceThresholds struct {
	High   float64 `yaml:"high"`
	Medium float64 `yaml:"medium"`
	Low    float64 `yaml:"low"`
}

// DynamicContainerDetector extends the basic detector with dynamic rules
type DynamicContainerDetector struct {
	rules          []ServerDetectionRule
	dynamicConfig  *DynamicRulesConfig
	configPath     string
	lastLoaded     time.Time
	mutex          sync.RWMutex
	cache          map[string]ServerType
	cacheExpiry    map[string]time.Time
}

// NewDynamicContainerDetector creates a detector with dynamic rule loading
func NewDynamicContainerDetector(configPath string) (*DynamicContainerDetector, error) {
	detector := &DynamicContainerDetector{
		configPath:  configPath,
		cache:       make(map[string]ServerType),
		cacheExpiry: make(map[string]time.Time),
	}

	// Load rules from config file
	if err := detector.LoadRulesFromConfig(); err != nil {
		// Fallback to built-in rules if config loading fails
		detector.rules = getBuiltInRules()
		return detector, fmt.Errorf("failed to load config, using built-in rules: %w", err)
	}

	return detector, nil
}

// LoadRulesFromConfig loads detection rules from YAML configuration
func (d *DynamicContainerDetector) LoadRulesFromConfig() error {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	// Read config file
	configFile := d.configPath
	if configFile == "" {
		// Default config path
		configFile = "/etc/keda/detection-rules.yaml"
		// Try relative path if default doesn't exist
		if _, err := os.Stat(configFile); os.IsNotExist(err) {
			configFile = filepath.Join("config", "detection-rules.yaml")
		}
	}

	data, err := os.ReadFile(configFile)
	if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	// Parse YAML
	var config DynamicRulesConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("failed to parse YAML config: %w", err)
	}

	// Convert dynamic rules to ServerDetectionRule format
	var rules []ServerDetectionRule
	
	// Process detection rules
	for _, dynRule := range config.DetectionRules {
		serverType := parseServerType(dynRule.ServerType)
		rule := ServerDetectionRule{
			ServerType:    serverType,
			ImagePatterns: dynRule.Patterns,
			Description:   dynRule.Description,
		}
		rules = append(rules, rule)
	}

	// Process custom rules
	for _, dynRule := range config.CustomRules {
		serverType := parseServerType(dynRule.ServerType)
		rule := ServerDetectionRule{
			ServerType:    serverType,
			ImagePatterns: dynRule.Patterns,
			Description:   dynRule.Description,
		}
		rules = append(rules, rule)
	}

	// Sort rules by priority (higher priority first)
	allRules := append(config.DetectionRules, config.CustomRules...)
	sort.Slice(allRules, func(i, j int) bool {
		return allRules[i].Priority > allRules[j].Priority
	})

	d.rules = rules
	d.dynamicConfig = &config
	d.lastLoaded = time.Now()

	return nil
}

// ReloadIfNeeded reloads configuration if file has been modified
func (d *DynamicContainerDetector) ReloadIfNeeded() error {
	configFile := d.configPath
	if configFile == "" {
		configFile = filepath.Join("config", "detection-rules.yaml")
	}

	info, err := os.Stat(configFile)
	if err != nil {
		return err
	}

	// Check if file has been modified since last load
	if info.ModTime().After(d.lastLoaded) {
		return d.LoadRulesFromConfig()
	}

	return nil
}

// DetectServerTypeWithCache detects server type with caching support
func (d *DynamicContainerDetector) DetectServerTypeWithCache(image string) ServerType {
	d.mutex.RLock()
	
	// Check cache if enabled
	if d.dynamicConfig != nil && d.dynamicConfig.Options.EnableCache {
		if cachedType, exists := d.cache[image]; exists {
			if expiry, hasExpiry := d.cacheExpiry[image]; hasExpiry {
				if time.Now().Before(expiry) {
					d.mutex.RUnlock()
					return cachedType
				}
			}
		}
	}
	d.mutex.RUnlock()

	// Perform detection
	serverType := d.detectServerType(image)

	// Update cache
	if d.dynamicConfig != nil && d.dynamicConfig.Options.EnableCache {
		d.mutex.Lock()
		d.cache[image] = serverType
		d.cacheExpiry[image] = time.Now().Add(time.Duration(d.dynamicConfig.Options.CacheTimeout) * time.Second)
		d.mutex.Unlock()
	}

	return serverType
}

// detectServerType performs the actual detection using dynamic rules
func (d *DynamicContainerDetector) detectServerType(image string) ServerType {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	imageLower := strings.ToLower(image)
	
	// Use longest match first if enabled
	if d.dynamicConfig != nil && d.dynamicConfig.Options.LongestMatchFirst {
		bestMatch := ServerTypeUnknown
		bestMatchLength := 0

		for _, rule := range d.rules {
			for _, pattern := range rule.ImagePatterns {
				if strings.Contains(imageLower, pattern) {
					if len(pattern) > bestMatchLength {
						bestMatch = rule.ServerType
						bestMatchLength = len(pattern)
					}
				}
			}
		}
		return bestMatch
	}

	// Standard first-match detection
	for _, rule := range d.rules {
		for _, pattern := range rule.ImagePatterns {
			if strings.Contains(imageLower, pattern) {
				return rule.ServerType
			}
		}
	}

	return ServerTypeUnknown
}

// GetGracefulShutdownCommands returns commands for a specific server type
func (d *DynamicContainerDetector) GetGracefulShutdownCommands(serverType string) []string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	if d.dynamicConfig == nil {
		return nil
	}

	// Search in detection rules
	for _, rule := range d.dynamicConfig.DetectionRules {
		if rule.ServerType == serverType {
			return rule.GracefulShutdownCommands
		}
	}

	// Search in custom rules
	for _, rule := range d.dynamicConfig.CustomRules {
		if rule.ServerType == serverType {
			return rule.GracefulShutdownCommands
		}
	}

	return nil
}

// ClearCache clears the detection cache
func (d *DynamicContainerDetector) ClearCache() {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	
	d.cache = make(map[string]ServerType)
	d.cacheExpiry = make(map[string]time.Time)
}

// GetCacheStats returns cache statistics
func (d *DynamicContainerDetector) GetCacheStats() (hits int, size int) {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	
	size = len(d.cache)
	// Count non-expired entries
	now := time.Now()
	for image, expiry := range d.cacheExpiry {
		if now.Before(expiry) {
			hits++
		} else {
			// Could clean up expired entries here
			delete(d.cache, image)
			delete(d.cacheExpiry, image)
		}
	}
	
	return hits, size
}

// parseServerType converts string to ServerType enum
func parseServerType(typeStr string) ServerType {
	switch strings.ToLower(typeStr) {
	case "nginx":
		return ServerTypeNginx
	case "apache":
		return ServerTypeApache
	case "tomcat":
		return ServerTypeTomcat
	case "nodejs":
		return ServerTypeNodeJS
	case "python":
		return ServerTypePython
	case "php":
		return ServerTypePHP
	case "go":
		return ServerTypeGo
	case "jvm":
		return ServerTypeJVM
	case "database":
		return ServerTypeDatabase
	case "messagequeue":
		return ServerTypeMessageQueue
	case "ruby":
		return ServerType(100) // Extended type
	case "dotnet":
		return ServerType(101) // Extended type
	case "rust":
		return ServerType(102) // Extended type
	default:
		return ServerTypeUnknown
	}
}

// getBuiltInRules returns the default built-in detection rules
func getBuiltInRules() []ServerDetectionRule {
	// Return the original hardcoded rules as fallback
	return []ServerDetectionRule{
		{
			ServerType:    ServerTypeMessageQueue,
			ImagePatterns: []string{"rabbitmq:", "kafka:", "apache-kafka", "nats:", "activemq:", "pulsar:", "nsq:", "zeromq:"},
			Description:   "Message queue systems",
		},
		{
			ServerType:    ServerTypeDatabase,
			ImagePatterns: []string{"mysql:", "postgres:", "postgresql:", "mongo:", "mongodb:", "redis:", "mariadb:", "cassandra:", "elasticsearch:", "sqlite"},
			Description:   "Database servers",
		},
		{
			ServerType:    ServerTypeJVM,
			ImagePatterns: []string{"java:", "openjdk:", "spring-boot", "maven:", "gradle:", "jdk", "jre"},
			Description:   "JVM-based applications",
		},
		{
			ServerType:    ServerTypeGo,
			ImagePatterns: []string{"golang:", "go:", "gin-", "echo-", "fiber-", "chi-", "gorilla-", "go-"},
			Description:   "Go applications",
		},
		{
			ServerType:    ServerTypeNodeJS,
			ImagePatterns: []string{"node:", "nodejs:", "npm:", "node-", "/node", "node_"},
			Description:   "Node.js applications",
		},
		{
			ServerType:    ServerTypePython,
			ImagePatterns: []string{"python:", "django", "flask", "fastapi", "gunicorn", "uwsgi"},
			Description:   "Python web applications",
		},
		{
			ServerType:    ServerTypePHP,
			ImagePatterns: []string{"php:", "apache-php", "nginx-php", "fpm", "laravel", "symfony", "wordpress"},
			Description:   "PHP web applications",
		},
		{
			ServerType:    ServerTypeTomcat,
			ImagePatterns: []string{"tomcat", "jetty"},
			Description:   "Java application servers",
		},
		{
			ServerType:    ServerTypeNginx,
			ImagePatterns: []string{"nginx"},
			Description:   "Nginx web server",
		},
		{
			ServerType:    ServerTypeApache,
			ImagePatterns: []string{"apache", "httpd"},
			Description:   "Apache HTTP Server",
		},
	}
}