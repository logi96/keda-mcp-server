#!/bin/bash

# KEDA Zero Scaling Test Runner
# =============================
# Unified test execution script for all KEDA zero scaling validation scenarios.
# Provides simple interface to run individual tests or complete test suites.

set -euo pipefail

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
CYAN='\033[0;36m'
NC='\033[0m'

# Configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NAMESPACE="${NAMESPACE:-default}"
OUTPUT_DIR="${OUTPUT_DIR:-./test-results}"
PYTHON_CMD="${PYTHON_CMD:-python3}"
VERBOSE="${VERBOSE:-false}"

# Test configurations
declare -A TEST_CONFIGS=(
    ["quick"]="Quick validation test (5 min)"
    ["comprehensive"]="Full integration test (30 min)"
    ["performance"]="Performance benchmarking (45 min)"
    ["stress"]="Stress testing (60 min)"
    ["monitor"]="Real-time monitoring (continuous)"
    ["traffic"]="Traffic pattern testing (15 min)"
    ["chaos"]="Chaos testing (20 min)"
)

print_header() {
    echo -e "${BLUE}================================================================${NC}"
    echo -e "${BLUE} KEDA Zero Scaling Test Suite${NC}"
    echo -e "${BLUE}================================================================${NC}"
}

print_status() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

print_test() {
    echo -e "${PURPLE}[TEST]${NC} $1"
}

show_usage() {
    cat << EOF
Usage: $0 [OPTIONS] [TEST_TYPE]

Test Types:
  quick           Quick validation (baseline + zero scaling)
  comprehensive   Complete test suite with all patterns
  performance     Performance benchmarking suite
  stress          Stress testing and limits validation
  monitor         Real-time scaling monitoring
  traffic         Traffic pattern validation
  chaos           Chaos testing scenarios
  all             Run all test types sequentially

Options:
  -h, --help              Show this help message
  -n, --namespace NS      Kubernetes namespace (default: default)
  -o, --output-dir DIR    Output directory (default: ./test-results)
  -v, --verbose          Enable verbose logging
  -d, --duration SEC     Test duration override
  -c, --concurrent NUM   Concurrent users override
  -r, --rps NUM          Requests per second override
  --validate-only        Only validate environment
  --list-tests           List available tests
  --cleanup              Clean up test resources
  --install-deps         Install Python dependencies

Environment Variables:
  NAMESPACE               Kubernetes namespace
  OUTPUT_DIR              Output directory
  PYTHON_CMD              Python command (default: python3)
  DURATION                Test duration
  RPS                     Requests per second
  CONCURRENT_USERS        Concurrent users

Examples:
  $0 quick                               # Quick validation
  $0 comprehensive -v                    # Verbose comprehensive test
  $0 performance -o results/             # Performance test with custom output
  $0 --validate-only                     # Environment validation
  $0 monitor -d 300                      # 5-minute monitoring

EOF
}

validate_prerequisites() {
    print_status "Validating prerequisites..."
    
    # Check Python
    if ! command -v "$PYTHON_CMD" &> /dev/null; then
        print_error "Python not found: $PYTHON_CMD"
        return 1
    fi
    
    # Check kubectl
    if ! command -v kubectl &> /dev/null; then
        print_error "kubectl not found"
        return 1
    fi
    
    # Check cluster connectivity
    if ! kubectl cluster-info &> /dev/null; then
        print_error "Cannot connect to Kubernetes cluster"
        return 1
    fi
    
    # Check namespace
    if ! kubectl get namespace "$NAMESPACE" &> /dev/null; then
        print_warning "Namespace $NAMESPACE not found, attempting to create..."
        kubectl create namespace "$NAMESPACE" || {
            print_error "Failed to create namespace $NAMESPACE"
            return 1
        }
    fi
    
    print_status "Prerequisites validated"
}

install_dependencies() {
    print_status "Installing Python dependencies..."
    
    if [ -f "$SCRIPT_DIR/requirements.txt" ]; then
        "$PYTHON_CMD" -m pip install -r "$SCRIPT_DIR/requirements.txt" || {
            print_error "Failed to install dependencies"
            return 1
        }
    fi
    
    print_status "Dependencies installed"
}

validate_environment() {
    print_status "Validating test environment..."
    
    "$PYTHON_CMD" "$SCRIPT_DIR/test-orchestrator.py" \
        --namespace "$NAMESPACE" \
        --validate-env || {
        print_error "Environment validation failed"
        return 1
    }
    
    print_status "Environment validation passed"
}

cleanup_resources() {
    print_status "Cleaning up test resources..."
    
    # Remove test pods
    kubectl delete pods -n "$NAMESPACE" -l app=traffic-generator --ignore-not-found=true
    kubectl delete pods -n "$NAMESPACE" -l app=test-runner --ignore-not-found=true
    
    # Remove temporary services
    kubectl delete services -n "$NAMESPACE" -l app=temporary-test --ignore-not-found=true
    
    print_status "Cleanup completed"
}

run_quick_test() {
    print_test "Running quick validation test..."
    
    "$PYTHON_CMD" "$SCRIPT_DIR/test-orchestrator.py" \
        --namespace "$NAMESPACE" \
        --suite quick \
        --output-dir "$OUTPUT_DIR" \
        ${VERBOSE:+--verbose}
}

run_comprehensive_test() {
    print_test "Running comprehensive test suite..."
    
    "$PYTHON_CMD" "$SCRIPT_DIR/test-orchestrator.py" \
        --namespace "$NAMESPACE" \
        --suite comprehensive \
        --output-dir "$OUTPUT_DIR" \
        ${VERBOSE:+--verbose}
}

run_performance_test() {
    print_test "Running performance benchmarks..."
    
    patterns="baseline zero_scaling"
    if [ "${STRESS_TEST:-false}" = "true" ]; then
        patterns="$patterns stress_test"
    fi
    
    "$PYTHON_CMD" "$SCRIPT_DIR/performance-benchmarker.py" \
        --namespace "$NAMESPACE" \
        --patterns $patterns \
        --output-dir "$OUTPUT_DIR" \
        ${VERBOSE:+--verbose}
}

run_stress_test() {
    print_test "Running stress tests..."
    
    "$PYTHON_CMD" "$SCRIPT_DIR/performance-benchmarker.py" \
        --namespace "$NAMESPACE" \
        --patterns stress_test spike_test wave_test \
        --output-dir "$OUTPUT_DIR" \
        ${VERBOSE:+--verbose}
}

run_monitoring() {
    local duration="${DURATION:-300}"
    print_test "Starting monitoring for ${duration} seconds..."
    
    "$PYTHON_CMD" "$SCRIPT_DIR/keda-monitor.py" \
        --namespace "$NAMESPACE" \
        --duration "$duration" \
        --dashboard \
        --output-dir "$OUTPUT_DIR" \
        ${VERBOSE:+--verbose}
}

run_traffic_test() {
    print_test "Running traffic pattern tests..."
    
    patterns="baseline_persistent traffic1_chain traffic2_independent"
    local duration="${DURATION:-120}"
    local rps="${RPS:-10}"
    local concurrent="${CONCURRENT_USERS:-5}"
    
    "$PYTHON_CMD" "$SCRIPT_DIR/advanced-traffic-generator.py" \
        --namespace "$NAMESPACE" \
        --pattern all \
        --duration "$duration" \
        --rps "$rps" \
        --concurrent "$concurrent" \
        --output "$OUTPUT_DIR/traffic_test_$(date +%Y%m%d_%H%M%S).json" \
        ${VERBOSE:+--verbose}
}

run_chaos_test() {
    print_test "Running chaos tests..."
    
    local duration="${DURATION:-240}"
    
    "$PYTHON_CMD" "$SCRIPT_DIR/advanced-traffic-generator.py" \
        --namespace "$NAMESPACE" \
        --pattern chaos_random \
        --duration "$duration" \
        --chaos \
        --output "$OUTPUT_DIR/chaos_test_$(date +%Y%m%d_%H%M%S).json" \
        ${VERBOSE:+--verbose}
}

run_all_tests() {
    print_test "Running all test types..."
    
    local start_time=$(date +%s)
    local failed_tests=()
    
    # Run tests in order
    local tests=("quick" "traffic" "performance" "chaos" "comprehensive")
    
    for test_type in "${tests[@]}"; do
        print_status "Starting test: $test_type"
        
        case "$test_type" in
            "quick") run_quick_test ;;
            "comprehensive") run_comprehensive_test ;;
            "performance") run_performance_test ;;
            "stress") run_stress_test ;;
            "traffic") run_traffic_test ;;
            "chaos") run_chaos_test ;;
        esac
        
        if [ $? -ne 0 ]; then
            failed_tests+=("$test_type")
            print_error "Test $test_type failed"
        else
            print_status "Test $test_type completed successfully"
        fi
        
        # Cool-down between tests
        sleep 30
    done
    
    local end_time=$(date +%s)
    local total_duration=$((end_time - start_time))
    
    print_header
    echo -e "${CYAN}All Tests Summary:${NC}"
    echo "Total Duration: $((total_duration / 60))m $((total_duration % 60))s"
    echo "Tests Run: ${#tests[@]}"
    echo "Failed Tests: ${#failed_tests[@]}"
    
    if [ ${#failed_tests[@]} -gt 0 ]; then
        echo -e "${RED}Failed:${NC} ${failed_tests[*]}"
        return 1
    else
        echo -e "${GREEN}All tests passed!${NC}"
        return 0
    fi
}

list_tests() {
    echo "Available test types:"
    echo
    for test in "${!TEST_CONFIGS[@]}"; do
        printf "  %-15s %s\n" "$test" "${TEST_CONFIGS[$test]}"
    done
    echo
    echo "Custom options:"
    echo "  all             Run all tests sequentially"
    echo "  --validate-only Environment validation only"
    echo "  --cleanup       Clean up test resources"
    echo "  --install-deps  Install Python dependencies"
}

generate_summary_report() {
    local output_file="$OUTPUT_DIR/test_summary_$(date +%Y%m%d_%H%M%S).html"
    
    print_status "Generating summary report: $output_file"
    
    cat > "$output_file" << 'EOF'
<!DOCTYPE html>
<html>
<head>
    <title>KEDA Zero Scaling Test Summary</title>
    <style>
        body { font-family: Arial, sans-serif; margin: 20px; }
        .header { background: #f0f8ff; padding: 20px; border-radius: 5px; }
        .section { margin: 20px 0; padding: 15px; border: 1px solid #ddd; border-radius: 5px; }
        .passed { color: #28a745; }
        .failed { color: #dc3545; }
        .timestamp { color: #6c757d; font-size: 0.9em; }
    </style>
</head>
<body>
    <div class="header">
        <h1>KEDA Zero Scaling Test Summary</h1>
        <p class="timestamp">Generated: $(date)</p>
    </div>
    
    <div class="section">
        <h2>Test Results</h2>
        <p>Check individual test result files in: <code>$OUTPUT_DIR</code></p>
    </div>
</body>
</html>
EOF
    
    print_status "Summary report generated: $output_file"
}

main() {
    local test_type=""
    local validate_only=false
    local list_tests_only=false
    local cleanup_only=false
    local install_deps_only=false
    
    # Parse command line arguments
    while [[ $# -gt 0 ]]; do
        case $1 in
            -h|--help)
                show_usage
                exit 0
                ;;
            -n|--namespace)
                NAMESPACE="$2"
                shift 2
                ;;
            -o|--output-dir)
                OUTPUT_DIR="$2"
                shift 2
                ;;
            -v|--verbose)
                VERBOSE=true
                shift
                ;;
            -d|--duration)
                DURATION="$2"
                shift 2
                ;;
            -c|--concurrent)
                CONCURRENT_USERS="$2"
                shift 2
                ;;
            -r|--rps)
                RPS="$2"
                shift 2
                ;;
            --validate-only)
                validate_only=true
                shift
                ;;
            --list-tests)
                list_tests_only=true
                shift
                ;;
            --cleanup)
                cleanup_only=true
                shift
                ;;
            --install-deps)
                install_deps_only=true
                shift
                ;;
            quick|comprehensive|performance|stress|monitor|traffic|chaos|all)
                test_type="$1"
                shift
                ;;
            *)
                print_error "Unknown option: $1"
                show_usage
                exit 1
                ;;
        esac
    done
    
    print_header
    
    # Handle special modes
    if [ "$list_tests_only" = true ]; then
        list_tests
        exit 0
    fi
    
    if [ "$install_deps_only" = true ]; then
        install_dependencies
        exit $?
    fi
    
    if [ "$cleanup_only" = true ]; then
        cleanup_resources
        exit $?
    fi
    
    if [ "$validate_only" = true ]; then
        validate_prerequisites
        validate_environment
        exit $?
    fi
    
    # Default to quick test if no type specified
    if [ -z "$test_type" ]; then
        test_type="quick"
    fi
    
    print_status "Configuration:"
    echo "  Test Type: $test_type"
    echo "  Namespace: $NAMESPACE"
    echo "  Output Dir: $OUTPUT_DIR"
    echo "  Verbose: $VERBOSE"
    echo ""
    
    # Create output directory
    mkdir -p "$OUTPUT_DIR"
    
    # Setup cleanup trap
    trap cleanup_resources EXIT
    
    # Validate prerequisites
    validate_prerequisites || exit 1
    
    # Validate environment
    validate_environment || exit 1
    
    # Execute test
    case "$test_type" in
        "quick")
            run_quick_test
            ;;
        "comprehensive")
            run_comprehensive_test
            ;;
        "performance")
            run_performance_test
            ;;
        "stress")
            run_stress_test
            ;;
        "monitor")
            run_monitoring
            ;;
        "traffic")
            run_traffic_test
            ;;
        "chaos")
            run_chaos_test
            ;;
        "all")
            run_all_tests
            ;;
        *)
            print_error "Unknown test type: $test_type"
            show_usage
            exit 1
            ;;
    esac
    
    local exit_code=$?
    
    # Generate summary report
    generate_summary_report
    
    if [ $exit_code -eq 0 ]; then
        print_status "Test execution completed successfully!"
        echo -e "${GREEN}Results available in: $OUTPUT_DIR${NC}"
    else
        print_error "Test execution failed!"
    fi
    
    exit $exit_code
}

# Execute main function with all arguments
main "$@"